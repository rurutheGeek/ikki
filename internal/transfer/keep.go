package transfer

import (
	"context"
	"fmt"
	"time"
)

const (
	keepFirst = 2 * time.Minute    // after the start
	keepEvery = time.Hour          // between two looks at what is due
	keepAge   = 7 * 24 * time.Hour // how old the answer for a work may get
	keepPause = 3 * time.Second    // between two works: AniList allows 30 requests a minute
)

// Keep asks again and again how much is out of the works in libraries that go
// on: volumes, episodes, and whether they are finished by now. Nothing but a
// timer is there between the rounds.
func (j *Jobs) Keep(ctx context.Context) {
	if j.Released == nil {
		return
	}
	var next func()
	next = func() {
		if ctx.Err() != nil {
			return
		}
		j.keepRound(ctx)
		time.AfterFunc(keepEvery, next)
	}
	time.AfterFunc(keepFirst, next)
}

// keepRound fetches the works that are due. A source that is busy or down ends
// the round, and the rest waits for the next one.
func (j *Jobs) keepRound(ctx context.Context) {
	ids, err := j.Store.ReleasedDue(ctx, keepAge)
	if err != nil {
		j.Log.Error("works to check", "err", err)
		return
	}
	checked := 0
	for _, id := range ids {
		err := j.keepOne(ctx, id)
		if _, busy := busyFor(err); busy || ctx.Err() != nil {
			j.Log.Warn("checking what is out stopped", "id", id, "left", len(ids)-checked, "err", err)
			return
		}
		if err != nil {
			j.Log.Warn("work not checked", "id", id, "err", err)
		}
		checked++
		if !j.pause(ctx, keepPause) {
			return
		}
	}
}

func (j *Jobs) keepOne(ctx context.Context, id string) (err error) {
	j.filling.Lock()
	defer j.filling.Unlock()
	defer func() {
		if p := recover(); p != nil { // one odd answer must not stop the server
			err = fmt.Errorf("panic: %v", p)
		}
	}()
	return j.Released(ctx, id)
}
