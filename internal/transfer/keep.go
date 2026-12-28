package transfer

import (
	"context"
	"fmt"
	"time"
)

const (
	keepFirst = 2 * time.Minute    // after the start
	keepEvery = time.Hour          // between two looks at what is due
	keepAge   = 7 * 24 * time.Hour // how old the answer for a work or a person may get
	keepPause = 3 * time.Second    // between two of them: AniList allows 30 requests a minute
)

// Keep asks again and again how much is out of the works in libraries that go
// on (volumes, episodes, and whether they are finished by now), and for new
// works of the people somebody follows. Nothing but a timer is there between
// the rounds.
func (j *Jobs) Keep(ctx context.Context) {
	var next func()
	next = func() {
		if ctx.Err() != nil {
			return
		}
		j.keepWorks(ctx)
		j.keepPeople(ctx)
		time.AfterFunc(keepEvery, next)
	}
	time.AfterFunc(keepFirst, next)
}

// NudgePeople looks at once at those who were just followed.
func (j *Jobs) NudgePeople() {
	if j.NewWorks == nil || !j.lookingAt.CompareAndSwap(false, true) {
		return
	}
	time.AfterFunc(time.Second, func() {
		j.lookingAt.Store(false)
		j.keepPeople(context.Background())
	})
}

func (j *Jobs) keepWorks(ctx context.Context) {
	j.keep(ctx, "works that go on", j.Store.ReleasedDue, j.Released)
}

func (j *Jobs) keepPeople(ctx context.Context) {
	j.keep(ctx, "people who are followed", j.Store.WorksDue, j.NewWorks)
}

// keep asks for everything that is due. A source that is busy or down ends the
// round, and the rest waits for the next one.
func (j *Jobs) keep(ctx context.Context, what string, due func(context.Context, time.Duration) ([]string, error), ask func(context.Context, string) error) {
	if ask == nil {
		return
	}
	ids, err := due(ctx, keepAge)
	if err != nil {
		j.Log.Error("what is due", "what", what, "err", err)
		return
	}
	for i, id := range ids {
		if i > 0 && !j.pause(ctx, keepPause) {
			return
		}
		err := j.keepOne(ctx, id, ask)
		if _, busy := busyFor(err); busy || ctx.Err() != nil {
			j.Log.Warn("stopped asking", "what", what, "id", id, "left", len(ids)-i, "err", err)
			return
		}
		if err != nil {
			j.Log.Warn("not asked", "what", what, "id", id, "err", err)
		}
	}
}

func (j *Jobs) keepOne(ctx context.Context, id string, ask func(context.Context, string) error) (err error) {
	j.filling.Lock()
	defer j.filling.Unlock()
	defer func() {
		if p := recover(); p != nil { // one odd answer must not stop the server
			err = fmt.Errorf("panic: %v", p)
		}
	}()
	return ask(ctx, id)
}
