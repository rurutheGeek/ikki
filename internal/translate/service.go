package translate

import (
	"context"
	"log/slog"
	"net/http"
	"os"
	"runtime/debug"
	"sync"
	"time"
)

// Lang is the only target language the model knows.
const Lang = "ja"

// Pending is a description still to translate.
type Pending struct {
	ID, Text string
}

// Store is what the service needs from the database.
type Store interface {
	TranslationEnabled(ctx context.Context) (bool, error)
	PendingTranslations(ctx context.Context, lang string, limit int) ([]Pending, int, error)
	SaveTranslation(ctx context.Context, id, lang, source, text string) error
}

// State is what the settings page shows.
type State string

const (
	StateOff         State = "off"
	StateDownloading State = "downloading"
	StateIdle        State = "idle"
	StateWorking     State = "working"
	StateError       State = "error"
)

type Status struct {
	State   State
	Pending int
	Err     string
}

// Service translates new descriptions in the background while enabled.
type Service struct {
	DataDir string
	Store   Store
	Log     *slog.Logger
	HTTP    *http.Client

	wake     chan struct{}
	mu       sync.Mutex
	status   Status
	once     sync.Once
	ctx      context.Context
	interval time.Duration
	running  bool
}

func (s *Service) init() {
	s.once.Do(func() {
		s.wake = make(chan struct{}, 1)
		s.status = Status{State: StateOff}
		if s.HTTP == nil {
			s.HTTP = &http.Client{Timeout: 10 * time.Minute}
		}
	})
}

// Start lets the service work under ctx and looks once at the setting:
// while translation is off no goroutine stays behind.
func (s *Service) Start(ctx context.Context, interval time.Duration) {
	s.init()
	s.mu.Lock()
	s.ctx, s.interval = ctx, interval
	s.mu.Unlock()
	s.Wake()
}

// Wake starts the worker if it is not running, or makes it look for work now.
func (s *Service) Wake() {
	s.init()
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.ctx == nil {
		return
	}
	if !s.running {
		s.running = true
		go s.loop()
	}
	select {
	case s.wake <- struct{}{}:
	default:
	}
}

// Nudge makes a running worker look for work; it starts nothing.
func (s *Service) Nudge() {
	s.init()
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.running {
		select {
		case s.wake <- struct{}{}:
		default:
		}
	}
}

func (s *Service) Status() Status {
	s.init()
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.status
}

func (s *Service) set(st Status) {
	s.mu.Lock()
	s.status = st
	s.mu.Unlock()
}

// loop works until translation is turned off or the context ends.
func (s *Service) loop() {
	s.mu.Lock()
	ctx, interval := s.ctx, s.interval
	s.mu.Unlock()
	t := time.NewTicker(interval)
	defer t.Stop()
	for {
		select {
		case <-s.wake:
		default:
		}
		s.pass(ctx)
		s.mu.Lock()
		if s.status.State == StateOff || ctx.Err() != nil {
			select {
			case <-s.wake: // woken meanwhile: look again
				s.mu.Unlock()
				continue
			default:
			}
			s.running = false
			s.mu.Unlock()
			return
		}
		s.mu.Unlock()
		select {
		case <-ctx.Done():
		case <-s.wake:
		case <-t.C:
		}
	}
}

const batch = 20

func (s *Service) pass(ctx context.Context) {
	on, err := s.Store.TranslationEnabled(ctx)
	if err != nil {
		s.set(Status{State: StateError, Err: err.Error()})
		return
	}
	if !on {
		if _, err := os.Stat(modelDir(s.DataDir)); err == nil {
			if err := Remove(s.DataDir); err != nil {
				s.Log.Warn("remove translation model", "err", err)
			}
		}
		s.set(Status{State: StateOff})
		return
	}
	if !Installed(s.DataDir) {
		s.set(Status{State: StateDownloading})
		if err := Download(s.HTTP, s.DataDir); err != nil {
			s.Log.Warn("download translation model", "err", err)
			s.set(Status{State: StateError, Err: err.Error()})
			return
		}
	}
	items, total, err := s.Store.PendingTranslations(ctx, Lang, batch)
	if err != nil {
		s.set(Status{State: StateError, Err: err.Error()})
		return
	}
	if len(items) == 0 {
		s.set(Status{State: StateIdle})
		return
	}
	s.set(Status{State: StateWorking, Pending: total})
	e, err := Load(s.DataDir)
	if err != nil {
		s.Log.Warn("load translation model", "err", err)
		s.set(Status{State: StateError, Err: err.Error()})
		return
	}
	defer func() {
		e.Close()
		debug.FreeOSMemory()
	}()
	for len(items) > 0 {
		for _, it := range items {
			if ctx.Err() != nil {
				return
			}
			if on, err := s.Store.TranslationEnabled(ctx); err != nil || !on {
				s.set(Status{State: StateOff}) // the loop looks once more and cleans up
				select {
				case s.wake <- struct{}{}:
				default:
				}
				return
			}
			out := ""
			if NeedsTranslation(it.Text) {
				out = e.Translate(it.Text)
			}
			if err := s.Store.SaveTranslation(ctx, it.ID, Lang, it.Text, out); err != nil {
				s.set(Status{State: StateError, Err: err.Error()})
				return
			}
			total--
			s.set(Status{State: StateWorking, Pending: max(total, 0)})
		}
		if items, total, err = s.Store.PendingTranslations(ctx, Lang, batch); err != nil {
			s.set(Status{State: StateError, Err: err.Error()})
			return
		}
	}
	s.set(Status{State: StateIdle})
}
