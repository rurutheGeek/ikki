package web

import (
	"context"
	"errors"
	"net/http"
	"strings"

	"github.com/rurutheGeek/ikki/internal/media"
	"github.com/rurutheGeek/ikki/internal/store"
)

func (s *Server) collectionsPage(w http.ResponseWriter, r *http.Request, u *store.User) {
	cols, err := s.Store.Collections(r.Context(), u.ID)
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	s.render(w, r, "collections", map[string]any{"Collections": cols})
}

func (s *Server) collectionSave(w http.ResponseWriter, r *http.Request, u *store.User) {
	r.ParseForm()
	c := store.Collection{ID: r.FormValue("id"), Name: r.FormValue("name"), Description: r.FormValue("description"),
		Collaborators: r.Form["collaborators"]}
	names, types := r.Form["field_name"], r.Form["field_type"]
	for i := range names {
		n := strings.TrimSpace(names[i])
		if n == "" {
			continue
		}
		t := "string"
		if i < len(types) {
			t = types[i]
		}
		c.Template = append(c.Template, store.InformationField{Name: n, Type: t})
	}
	id, err := s.saveCollection(r.Context(), u, c)
	switch {
	case errors.Is(err, errTooLong):
		setFlash(w, "error.too_long")
		back(w, r, "/collections")
		return
	case errors.Is(err, errEmpty):
		setFlash(w, "collection.name_required")
		back(w, r, "/collections")
		return
	case errors.Is(err, store.ErrNameTaken):
		setFlash(w, "collection.name_taken")
		back(w, r, "/collections")
		return
	case err != nil:
		s.serverError(w, r, err)
		return
	}
	setFlash(w, "flash.saved")
	http.Redirect(w, r, "/collections/"+id, http.StatusSeeOther)
}

// entityCard is anything shown as a poster card.
type entityCard struct {
	Lot     string
	ID      string
	Title   string
	Image   string
	Sub     string
	Href    string
	Info    map[string]string
	AddedBy string
	Item    *store.UserMediaItem // of works
}

func (s *Server) cardFor(ctx context.Context, lot, id string) *entityCard {
	switch lot {
	case "metadata":
		m, err := s.Store.Metadata(ctx, id)
		if err != nil {
			return nil
		}
		return &entityCard{Lot: lot, ID: id, Title: m.Title, Image: m.Image(), Sub: string(m.Lot), Href: "/item/" + id}
	case "metadata_group":
		g, err := s.Store.Group(ctx, id)
		if err != nil {
			return nil
		}
		return &entityCard{Lot: lot, ID: id, Title: g.Title, Image: first(g.Images), Href: "/group/" + id}
	case "person":
		p, err := s.Store.Person(ctx, id)
		if err != nil {
			return nil
		}
		return &entityCard{Lot: lot, ID: id, Title: p.Name, Image: first(p.Images), Href: "/person/" + id}
	}
	return nil
}

func first(s []string) string {
	if len(s) == 0 {
		return ""
	}
	return s[0]
}

func (s *Server) collectionPage(w http.ResponseWriter, r *http.Request, u *store.User) {
	c, err := s.Store.Collection(r.Context(), r.PathValue("id"))
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	if !c.CanEdit(u.ID) {
		s.errorPage(w, r, http.StatusNotFound, "error.not_found")
		return
	}
	pg := max(atoi(r.URL.Query().Get("page"), 1), 1)
	entries, total, err := s.Store.CollectionEntries(r.Context(), c.ID, pageSize, (pg-1)*pageSize)
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	var cards []*entityCard
	for _, e := range entries {
		if card := s.cardFor(r.Context(), e.EntityLot, e.EntityID); card != nil {
			card.Info = e.Information
			card.AddedBy = e.AddedBy
			if m, err := s.Store.Metadata(r.Context(), e.EntityID); e.EntityLot == "metadata" && err == nil {
				if c := s.cards(r.Context(), u, []*store.Metadata{m}); len(c) == 1 {
					card.Item = &c[0]
				}
			}
			cards = append(cards, card)
		}
	}
	reviews, _ := s.Store.EntityReviews(r.Context(), u.ID, "collection", c.ID)
	s.render(w, r, "collection", map[string]any{"C": c, "Cards": cards, "Total": total, "Page": pg,
		"Pages": (total + pageSize - 1) / pageSize, "Reviews": reviews})
}

func (s *Server) collectionDelete(w http.ResponseWriter, r *http.Request, u *store.User) {
	err := s.Store.DeleteCollection(r.Context(), u.ID, r.PathValue("id"))
	if errors.Is(err, store.ErrSystemCollection) {
		setFlash(w, "collection.system")
		back(w, r, "/collections")
		return
	}
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	setFlash(w, "flash.deleted")
	http.Redirect(w, r, "/collections", http.StatusSeeOther)
}

func (s *Server) collectionAdd(w http.ResponseWriter, r *http.Request, u *store.User) {
	c, err := s.Store.Collection(r.Context(), r.PathValue("id"))
	if err != nil || !c.CanEdit(u.ID) {
		s.errorPage(w, r, http.StatusNotFound, "error.not_found")
		return
	}
	info := map[string]string{}
	for _, f := range c.Template {
		info[f.Name] = r.FormValue("info_" + f.Name)
	}
	if err := s.addToCollection(r.Context(), u, c, r.FormValue("entity_lot"), r.FormValue("entity_id"), info); errors.Is(err, errBadLot) || errors.Is(err, errEmpty) {
		s.errorPage(w, r, http.StatusBadRequest, "error.bad_request")
		return
	} else if err != nil {
		s.serverError(w, r, err)
		return
	}
	setFlash(w, "flash.added_to_collection")
	back(w, r, "/collections/"+c.ID)
}

func (s *Server) collectionRemove(w http.ResponseWriter, r *http.Request, u *store.User) {
	c, err := s.Store.Collection(r.Context(), r.PathValue("id"))
	if err != nil || !c.CanEdit(u.ID) {
		s.errorPage(w, r, http.StatusNotFound, "error.not_found")
		return
	}
	lot := r.FormValue("entity_lot")
	if lot == "" {
		lot = "metadata"
	}
	s.Store.RemoveFromCollection(r.Context(), c.ID, lot, r.FormValue("entity_id"))
	setFlash(w, "flash.removed_from_collection")
	back(w, r, "/collections/"+c.ID)
}

func (s *Server) genresPage(w http.ResponseWriter, r *http.Request, u *store.User) {
	q := r.URL.Query()
	pg := max(atoi(q.Get("page"), 1), 1)
	gs, total, err := s.Store.Genres(r.Context(), 60, (pg-1)*60, q.Get("q"))
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	s.render(w, r, "genres", map[string]any{"Genres": gs, "Total": total, "Page": pg, "Pages": (total + 59) / 60, "Q": q.Get("q")})
}

func (s *Server) genrePage(w http.ResponseWriter, r *http.Request, u *store.User) {
	pg := max(atoi(r.URL.Query().Get("page"), 1), 1)
	g, items, total, err := s.Store.GenreItems(r.Context(), r.PathValue("id"), pageSize, (pg-1)*pageSize)
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	s.render(w, r, "genre", map[string]any{"G": g, "Items": s.cards(r.Context(), u, items), "Total": total, "Page": pg, "Pages": (total + pageSize - 1) / pageSize})
}

func (s *Server) groupPage(w http.ResponseWriter, r *http.Request, u *store.User) {
	ctx := r.Context()
	g, err := s.Store.Group(ctx, r.PathValue("id"))
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	if p, ok := s.Registry.Get(g.Source); ok && g.IsPartial {
		if gp, ok := p.(media.GroupProvider); ok {
			if d, err := gp.GroupDetails(ctx, g.Lot, g.Identifier); err == nil {
				s.Store.SaveGroupDetails(ctx, g.ID, d)
				g, _ = s.Store.Group(ctx, g.ID)
			}
		}
	}
	items, _ := s.Store.GroupItems(ctx, g.ID)
	reviews, _ := s.Store.EntityReviews(ctx, u.ID, "metadata_group", g.ID)
	cols, _ := s.Store.Collections(ctx, u.ID)
	s.render(w, r, "group", map[string]any{"G": g, "Items": s.cards(ctx, u, items), "Reviews": reviews, "Collections": cols})
}

func (s *Server) personPage(w http.ResponseWriter, r *http.Request, u *store.User) {
	ctx := r.Context()
	p, err := s.Store.Person(ctx, r.PathValue("id"))
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	if prov, ok := s.Registry.Get(p.Source); ok && p.IsPartial {
		if pp, ok := prov.(media.PersonProvider); ok {
			if d, err := pp.PersonDetails(ctx, p.Identifier); err == nil {
				s.Store.SavePersonDetails(ctx, p.ID, d)
				p, _ = s.Store.Person(ctx, p.ID)
			}
		}
	}
	credits, _ := s.Store.PersonWorks(ctx, p.ID)
	ms := make([]*store.Metadata, len(credits))
	for i := range credits {
		ms[i] = credits[i].Metadata
	}
	type work struct {
		store.PersonWork
		Item store.UserMediaItem
	}
	var works []work
	for i, it := range s.cards(ctx, u, ms) {
		works = append(works, work{credits[i], it})
	}
	reviews, _ := s.Store.EntityReviews(ctx, u.ID, "person", p.ID)
	cols, _ := s.Store.Collections(ctx, u.ID)
	s.render(w, r, "person", map[string]any{"P": p, "Works": works, "Reviews": reviews, "Collections": cols})
}
