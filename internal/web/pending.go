package web

import (
	"sync"
	"time"

	"github.com/rurutheGeek/ikki/internal/auth"
)

// pending holds half-finished logins and registrations for a few minutes, in
// memory: after a restart they simply start again. The size is bounded, since
// some can be started without logging in.
type pending[T any] struct {
	mu    sync.Mutex
	items map[string]*pendingItem[T]
}

type pendingItem[T any] struct {
	v       T
	expires time.Time
	tries   int
}

const (
	pendingTTL = 5 * time.Minute
	pendingMax = 500
)

// put stores v and returns the token that finds it again.
func (p *pending[T]) put(v T) string {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.items == nil {
		p.items = map[string]*pendingItem[T]{}
	}
	now := time.Now()
	if len(p.items) >= pendingMax {
		oldest, when := "", now.Add(pendingTTL)
		for k, it := range p.items {
			if now.After(it.expires) {
				delete(p.items, k)
			} else if !it.expires.After(when) {
				oldest, when = k, it.expires
			}
		}
		if len(p.items) >= pendingMax {
			delete(p.items, oldest)
		}
	}
	token, hash := auth.NewToken()
	p.items[hash] = &pendingItem[T]{v: v, expires: now.Add(pendingTTL)}
	return token
}

func (p *pending[T]) get(token string) (T, bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	it := p.items[auth.HashToken(token)]
	if it == nil || time.Now().After(it.expires) {
		var zero T
		return zero, false
	}
	return it.v, true
}

// take returns the item and forgets it, so it can be used only once.
func (p *pending[T]) take(token string) (T, bool) {
	v, ok := p.get(token)
	p.drop(token)
	return v, ok
}

// fail counts a wrong answer and reports whether that was the last one allowed.
func (p *pending[T]) fail(token string, max int) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	k := auth.HashToken(token)
	it := p.items[k]
	if it == nil {
		return true
	}
	it.tries++
	if it.tries < max {
		return false
	}
	delete(p.items, k)
	return true
}

func (p *pending[T]) drop(token string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	delete(p.items, auth.HashToken(token))
}

// dropIf forgets every item match says, e.g. all of one user's.
func (p *pending[T]) dropIf(match func(T) bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	for k, it := range p.items {
		if match(it.v) {
			delete(p.items, k)
		}
	}
}
