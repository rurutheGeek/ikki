package web

import (
	"strings"
	"sync"
	"time"
)

// loginLimiter locks a user name for a while after repeated wrong passwords.
// It is keyed by name, not address: behind a reverse proxy every request
// comes from the same address.
type loginLimiter struct {
	mu    sync.Mutex
	fails map[string]*loginFails
	// max failures within window lock the key; zero means the password limits.
	max    int
	window time.Duration
}

type loginFails struct {
	n     int
	first time.Time
}

const (
	maxLoginFails = 5
	loginWindow   = 15 * time.Minute

	// A six-digit code is guessable, and whoever tries already has the
	// password, so the second step is limited more tightly.
	maxCodeFails = 10
	codeWindow   = 24 * time.Hour
)

func (l *loginLimiter) limits() (int, time.Duration) {
	if l.max == 0 {
		return maxLoginFails, loginWindow
	}
	return l.max, l.window
}

func (l *loginLimiter) key(name string) string { return strings.ToLower(strings.TrimSpace(name)) }

// Try counts one attempt for name and reports whether it may go ahead; Succeed
// forgets the attempts after a right answer. Checking and counting at once
// means that requests sent together cannot all slip in under the limit.
func (l *loginLimiter) Try(name string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.fails == nil {
		l.fails = map[string]*loginFails{}
	}
	now := time.Now()
	max, window := l.limits()
	if len(l.fails) > 10000 { // forget old entries so the map stays small
		for k, f := range l.fails {
			if now.Sub(f.first) >= window {
				delete(l.fails, k)
			}
		}
	}
	k := l.key(name)
	f := l.fails[k]
	if f == nil || now.Sub(f.first) >= window {
		f = &loginFails{first: now}
		l.fails[k] = f
	}
	if f.n >= max {
		return false
	}
	f.n++
	return true
}

func (l *loginLimiter) Succeed(name string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	delete(l.fails, l.key(name))
}

// Length limits for text people type, in characters.
const (
	maxNameLen        = 64
	maxReviewLen      = 10000
	maxMemoLen        = 5000
	maxCommentLen     = 2000
	maxCollectionName = 100
	maxDescriptionLen = 4000
)

// maxSearchPage bounds search paging: some sources (YouTube Music) reach a
// page by walking every page before it.
const maxSearchPage = 20

// maxImportSize bounds an import upload (the file plus the form around it).
const maxImportSize = 65 << 20

func tooLong(s string, n int) bool { return len([]rune(s)) > n }
