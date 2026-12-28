package web

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/rurutheGeek/ikki/internal/db"
	"github.com/rurutheGeek/ikki/internal/media"
	"github.com/rurutheGeek/ikki/internal/store"
)

// followable reports whether the source of a person tells about new works.
func (s *Server) followable(p *store.Person) bool {
	prov, _ := s.Registry.Get(p.Source)
	n, ok := prov.(media.NewWorkProvider)
	return ok && n.TellsNewWorks()
}

// ensurePerson fetches a person and their works when they are partial or stale.
func (s *Server) ensurePerson(ctx context.Context, p *store.Person) *store.Person {
	if !p.IsPartial && time.Since(db.ParseTime(p.LastUpdatedOn)) < staleAfter {
		return p
	}
	if _, err := s.fetchPerson(ctx, p); err != nil {
		if !errors.Is(err, errNoPeople) {
			s.Log.Warn("person not fetched", "id", p.ID, "err", err)
		}
		return p
	}
	if full, err := s.Store.Person(ctx, p.ID); err == nil {
		return full
	}
	return p
}

var errNoPeople = errors.New("the source has no pages of people")

func (s *Server) fetchPerson(ctx context.Context, p *store.Person) (media.PersonDetails, error) {
	prov, _ := s.Registry.Get(p.Source)
	pp, ok := prov.(media.PersonProvider)
	if !ok {
		return media.PersonDetails{}, errNoPeople
	}
	asking, cancel := context.WithTimeout(ctx, 25*time.Second)
	defer cancel()
	d, err := pp.PersonDetails(asking, p.Identifier)
	if err != nil {
		return d, err
	}
	return d, s.Store.SavePersonDetails(ctx, p.ID, d)
}

// CheckPerson looks for new works of somebody who is followed and tells the
// followers about them.
func (s *Server) CheckPerson(ctx context.Context, personID string) error {
	p, err := s.Store.Person(ctx, personID)
	if err != nil {
		return err
	}
	d, err := s.fetchPerson(ctx, p)
	if errors.Is(err, errNoPeople) {
		return nil // its key is missing for now
	}
	if err != nil && !errors.Is(err, media.ErrNotFound) {
		return err
	}
	now := time.Now()
	var works []store.NewWork
	known, busy := map[string]bool{}, false
	for _, w := range d.Works {
		if w.Minor || !w.New(now) && !d.Undated {
			continue
		}
		m, err := s.Store.MetadataBySource(ctx, w.Item.Source, w.Item.Lot, w.Item.Identifier)
		if err != nil {
			return err
		}
		if !known[m.ID] { // one can have several parts in a work
			known[m.ID] = true
			works = append(works, store.NewWork{MetadataID: m.ID, Release: w.Release, Known: !d.Undated})
			// they are shown and told with their full details and the title in the
			// reader's language, unless the source has had enough
			if m.IsPartial && !d.Undated && !busy {
				busy = s.FillDetails(ctx, m.ID) != nil
				select {
				case <-ctx.Done():
					return ctx.Err()
				case <-time.After(s.FillPause):
				}
			}
		}
	}
	added, err := s.Store.SaveNewWorks(ctx, p.ID, works)
	if err != nil {
		return err
	}
	for _, w := range added {
		if d.Undated { // too many to fetch before it is known which are new
			s.FillDetails(ctx, w.MetadataID)
		}
		s.Notifier.NewWork(ctx, p, w)
	}
	return nil
}

func (s *Server) personFollow(w http.ResponseWriter, r *http.Request, u *store.User) {
	id := r.PathValue("id")
	if err := s.follow(r.Context(), u, id, r.FormValue("on") == "1"); err != nil {
		s.serverError(w, r, err)
		return
	}
	http.Redirect(w, r, "/person/"+id, http.StatusSeeOther)
}

func (s *Server) follow(ctx context.Context, u *store.User, personID string, on bool) error {
	if err := s.Store.Follow(ctx, u.ID, personID, on); err != nil {
		return err
	}
	if on && s.Imports != nil {
		s.Imports.NudgePeople()
	}
	return nil
}

// comingLimit is how many works to come are listed.
const comingLimit = 60

// followingPage lists whom one follows, and what is to come of them.
func (s *Server) followingPage(w http.ResponseWriter, r *http.Request, u *store.User) {
	people, err := s.Store.Following(r.Context(), u.ID)
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	coming, err := s.coming(r.Context(), u, u.ID)
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	s.render(w, r, "following", map[string]any{"People": people, "Coming": coming})
}

type comingCard struct {
	Item    store.UserMediaItem
	Release string
}

// coming are the works to come of those somebody follows, with the marks of the viewer.
func (s *Server) coming(ctx context.Context, viewer *store.User, userID string) ([]comingCard, error) {
	coming, err := s.Store.ComingWorks(ctx, userID, comingLimit)
	if err != nil {
		return nil, err
	}
	works := make([]*store.Metadata, len(coming))
	for i, c := range coming {
		works[i] = c.Metadata
	}
	var list []comingCard
	for i, it := range s.cards(ctx, viewer, works) {
		list = append(list, comingCard{it, coming[i].Release})
	}
	return list, nil
}

// ---- JSON API ----

func (s *Server) apiFollow(w http.ResponseWriter, r *http.Request, u *store.User) {
	err := s.follow(r.Context(), u, r.PathValue("id"), r.Method == http.MethodPut)
	if errors.Is(err, media.ErrNotFound) {
		apiErr(w, 404, "not found")
		return
	}
	if err != nil {
		apiFail(w, err, "follow")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) apiFollowing(w http.ResponseWriter, r *http.Request, u *store.User) {
	ctx := r.Context()
	who, err := s.Store.User(ctx, r.PathValue("id"))
	if err != nil {
		apiErr(w, 404, "not found")
		return
	}
	people, err := s.Store.Following(ctx, who.ID)
	if err != nil {
		apiFail(w, err, "following")
		return
	}
	coming, err := s.Store.ComingWorks(ctx, who.ID, comingLimit)
	if err != nil {
		apiFail(w, err, "following")
		return
	}
	ps, ws := []map[string]any{}, []map[string]any{}
	for _, p := range people {
		ps = append(ps, map[string]any{"id": p.ID, "name": p.Name, "source": p.Source, "identifier": p.Identifier, "image": first(p.Images)})
	}
	for _, c := range coming {
		ws = append(ws, map[string]any{"item": toAPIItem(c.Metadata), "release": c.Release})
	}
	writeJSON(w, 200, map[string]any{"people": ps, "coming": ws})
}
