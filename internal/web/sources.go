package web

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/rurutheGeek/ikki/internal/config"
	"github.com/rurutheGeek/ikki/internal/media"
	"github.com/rurutheGeek/ikki/internal/providers"
)

// Keys of the sources can be set by the environment or on the admin page. The
// saved ones live in app_setting and are never shown again.
const keySetting = "sourcekey."

const maxKeyLen = 2000

var (
	errKeyFromEnv = errors.New("this key is set by an environment variable")
	errKeyMissing = errors.New("every field is required")
)

// keyRejected is a key that did not work when it was tried.
type keyRejected struct{ err error }

func (e keyRejected) Error() string { return e.err.Error() }

func (s *Server) savedKeys(ctx context.Context) map[string]string {
	out := map[string]string{}
	for _, k := range providers.AllKeyed {
		for _, f := range k.Fields {
			if v, err := s.Store.Setting(ctx, keySetting+f.ID); err == nil && v != "" {
				out[f.ID] = v
			}
		}
	}
	return out
}

// keys returns the keys in force: the environment's, filled with the saved ones.
func (s *Server) keys(ctx context.Context) config.Providers {
	return providers.Merge(s.Cfg.Providers, s.savedKeys(ctx))
}

// LoadKeys enables the sources whose keys were saved. Call it once at start.
func (s *Server) LoadKeys(ctx context.Context) {
	p := s.keys(ctx)
	for _, k := range providers.AllKeyed {
		if k.Build != nil && !k.FromEnv(s.Cfg.Providers) && k.Complete(p) {
			s.Registry.Set(k.Source, k.Build(p))
		}
	}
	if s.KeysChanged != nil {
		s.KeysChanged(p)
	}
}

func keyedByID(id string) (providers.Keyed, bool) {
	for _, k := range providers.AllKeyed {
		if k.ID == id {
			return k, true
		}
	}
	return providers.Keyed{}, false
}

// saveKeys tries a source's new key and, when it works, stores it and enables
// the source at once. values is keyed by field ID.
func (s *Server) saveKeys(ctx context.Context, k providers.Keyed, values map[string]string) error {
	if k.FromEnv(s.Cfg.Providers) {
		return errKeyFromEnv
	}
	p := s.Cfg.Providers
	for _, f := range k.Fields {
		v := strings.TrimSpace(values[f.ID])
		if v == "" || len(v) > maxKeyLen || strings.ContainsAny(v, "\r\n") {
			return errKeyMissing
		}
		*f.Value(&p) = v
	}
	var prov media.Provider
	if k.Build != nil {
		prov = k.Build(p)
		if err := s.tryProvider(ctx, prov, k.Lots[0]); err != nil {
			return keyRejected{err}
		}
	}
	s.keyMu.Lock()
	defer s.keyMu.Unlock()
	for _, f := range k.Fields {
		if err := s.Store.SetSetting(ctx, keySetting+f.ID, *f.Value(&p)); err != nil {
			return fmt.Errorf("save key: %w", err)
		}
	}
	if prov != nil {
		s.Registry.Set(k.Source, prov)
	}
	if s.KeysChanged != nil {
		s.KeysChanged(s.keys(ctx))
	}
	return nil
}

// tryProvider asks the source one question, so a wrong key shows at once.
func (s *Server) tryProvider(ctx context.Context, p media.Provider, lot media.Lot) error {
	if s.TryProvider != nil {
		return s.TryProvider(ctx, p, lot)
	}
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	_, err := p.Search(ctx, lot, "love", 1)
	return err
}

// deleteKeys removes a saved key and disables its source.
func (s *Server) deleteKeys(ctx context.Context, k providers.Keyed) error {
	if k.FromEnv(s.Cfg.Providers) {
		return errKeyFromEnv
	}
	s.keyMu.Lock()
	defer s.keyMu.Unlock()
	for _, f := range k.Fields {
		if err := s.Store.SetSetting(ctx, keySetting+f.ID, ""); err != nil {
			return fmt.Errorf("delete key: %w", err)
		}
	}
	if k.Build != nil {
		s.Registry.Set(k.Source, nil)
	}
	if s.KeysChanged != nil {
		s.KeysChanged(s.keys(ctx))
	}
	return nil
}

// sourceKey is the state of one source's key, without its value.
type sourceKey struct {
	providers.Keyed
	Set     bool // a complete key is in force
	FromEnv bool
}

func (s *Server) sourceKeys(ctx context.Context) []sourceKey {
	p := s.keys(ctx)
	var out []sourceKey
	for _, k := range providers.AllKeyed {
		out = append(out, sourceKey{Keyed: k, Set: k.Complete(p), FromEnv: k.FromEnv(s.Cfg.Providers)})
	}
	return out
}
