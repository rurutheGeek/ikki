package media

import (
	"slices"
	"sort"
	"sync"
)

// Registry holds the enabled providers. It can change while the server runs,
// when an administrator sets or removes a source's key.
type Registry struct {
	mu        sync.RWMutex
	providers map[Source]Provider
	added     map[Source]Provider // by plugins
}

func NewRegistry(ps ...Provider) *Registry {
	r := &Registry{providers: map[Source]Provider{}}
	for _, p := range ps {
		if p != nil {
			r.providers[p.Source()] = p
		}
	}
	return r
}

// Set enables the provider of a source, or disables the source when p is nil.
func (r *Registry) Set(s Source, p Provider) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if p == nil {
		delete(r.providers, s)
		return
	}
	r.providers[s] = p
}

// SetAdded replaces the providers of plugins. They come after ikki's own and
// cannot take the place of one.
func (r *Registry) SetAdded(ps []Provider) {
	m := map[Source]Provider{}
	for _, p := range ps {
		m[p.Source()] = p
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.added = m
}

// IsOwn reports whether ikki itself has a source of this name.
func IsOwn(s Source) bool {
	if s == Custom {
		return true
	}
	for _, list := range LotSources {
		if slices.Contains(list, s) {
			return true
		}
	}
	return false
}

func (r *Registry) Get(s Source) (Provider, bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	p, ok := r.providers[s]
	if !ok {
		p, ok = r.added[s]
	}
	return p, ok
}

// SourcesFor returns enabled sources for a lot, preferred first.
func (r *Registry) SourcesFor(l Lot) []Source {
	r.mu.RLock()
	defer r.mu.RUnlock()
	var out []Source
	for _, s := range LotSources[l] {
		if _, ok := r.providers[s]; ok {
			out = append(out, s)
		}
	}
	own := len(out)
	for s, p := range r.added {
		if slices.Contains(p.Lots(), l) {
			out = append(out, s)
		}
	}
	slices.Sort(out[own:])
	return out
}

// EnabledLots returns lots with at least one provider. Custom media is always allowed.
func (r *Registry) EnabledLots() []Lot {
	var out []Lot
	for _, l := range AllLots() {
		if len(r.SourcesFor(l)) > 0 {
			out = append(out, l)
		}
	}
	return out
}

func (r *Registry) Sources() []Source {
	r.mu.RLock()
	defer r.mu.RUnlock()
	var out []Source
	for s := range r.providers {
		out = append(out, s)
	}
	for s := range r.added {
		out = append(out, s)
	}
	sort.Slice(out, func(i, j int) bool { return out[i] < out[j] })
	return out
}
