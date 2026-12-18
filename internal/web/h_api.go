package web

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/rurutheGeek/ikki/internal/media"
	"github.com/rurutheGeek/ikki/internal/store"
	"github.com/rurutheGeek/ikki/internal/transfer"
)

// JSON API under /api/v1. Authenticate with "Authorization: Bearer <token>"
// (create tokens in Settings → API tokens) or a browser session.

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	json.NewEncoder(w).Encode(v)
}

func apiErr(w http.ResponseWriter, code int, msg string) {
	writeJSON(w, code, map[string]string{"error": msg})
}

func (s *Server) apiRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/v1/me", s.requireUser(s.apiMe))
	mux.HandleFunc("GET /api/v1/search", s.requireUser(s.apiSearch))
	mux.HandleFunc("POST /api/v1/items", s.requireUser(s.apiOpen))
	mux.HandleFunc("GET /api/v1/items/{id}", s.requireUser(s.apiItem))
	mux.HandleFunc("POST /api/v1/items/{id}/seen", s.requireUser(s.apiSeen))
	mux.HandleFunc("GET /api/v1/media", s.requireUser(s.apiMedia))
	mux.HandleFunc("POST /api/v1/reviews", s.requireUser(s.apiReview))
	mux.HandleFunc("GET /api/v1/activity", s.requireUser(s.apiActivity))
	mux.HandleFunc("GET /api/v1/collections", s.requireUser(s.apiCollections))
	mux.HandleFunc("POST /api/v1/collections/{id}/items", s.requireUser(s.apiCollectionAdd))
	mux.HandleFunc("GET /api/v1/export", s.requireUser(func(w http.ResponseWriter, r *http.Request, u *store.User) {
		w.Header().Set("Content-Type", "application/json")
		transfer.Export(r.Context(), s.Store, u.ID, w)
	}))
}

type apiItem struct {
	ID          string          `json:"id"`
	Lot         media.Lot       `json:"lot"`
	Source      media.Source    `json:"source"`
	Identifier  string          `json:"identifier"`
	Title       string          `json:"title"`
	Image       string          `json:"image,omitempty"`
	PublishYear int             `json:"publish_year,omitempty"`
	Description string          `json:"description,omitempty"`
	Specifics   media.Specifics `json:"specifics"`
	SourceURL   string          `json:"source_url,omitempty"`
}

func toAPIItem(m *store.Metadata) apiItem {
	return apiItem{ID: m.ID, Lot: m.Lot, Source: m.Source, Identifier: m.Identifier, Title: m.Title, Image: m.Image(),
		PublishYear: m.PublishYear, Description: m.Description, Specifics: m.Specifics, SourceURL: m.SourceURL}
}

type apiReviewOut struct {
	ID         string              `json:"id"`
	User       string              `json:"user"`
	EntityLot  string              `json:"entity_lot"`
	EntityID   string              `json:"entity_id"`
	Rating     *float64            `json:"rating"`
	Text       string              `json:"text,omitempty"`
	IsSpoiler  bool                `json:"is_spoiler"`
	Visibility string              `json:"visibility"`
	PostedOn   string              `json:"posted_on"`
	Comments   []map[string]string `json:"comments,omitempty"`
}

func toAPIReview(r *store.Review) apiReviewOut {
	o := apiReviewOut{ID: r.ID, User: r.UserName, EntityLot: r.EntityLot, EntityID: r.EntityID, Rating: r.Rating, Text: r.Text,
		IsSpoiler: r.IsSpoiler, Visibility: r.Visibility, PostedOn: r.PostedOn}
	for _, c := range r.Comments {
		o.Comments = append(o.Comments, map[string]string{"id": c.ID, "user": c.UserName, "text": c.Text, "posted_on": c.PostedOn})
	}
	return o
}

func (s *Server) apiMe(w http.ResponseWriter, r *http.Request, u *store.User) {
	writeJSON(w, 200, map[string]any{"id": u.ID, "name": u.Name, "admin": u.IsAdmin(), "preferences": u.Preferences,
		"lots": s.Registry.EnabledLots(), "sources": s.Registry.Sources()})
}

func (s *Server) apiSearch(w http.ResponseWriter, r *http.Request, u *store.User) {
	q := r.URL.Query()
	lot, ok := media.ParseLot(q.Get("lot"))
	if !ok {
		apiErr(w, 400, "lot is required")
		return
	}
	src := media.Source(q.Get("source"))
	if src == "" {
		if ss := s.Registry.SourcesFor(lot); len(ss) > 0 {
			src = ss[0]
		}
	}
	p, ok := s.Registry.Get(src)
	if !ok {
		apiErr(w, 400, "source not available")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
	defer cancel()
	res, err := p.Search(ctx, lot, q.Get("q"), min(max(atoi(q.Get("page"), 1), 1), maxSearchPage))
	if err != nil {
		apiErr(w, 502, err.Error())
		return
	}
	for i := range res.Items {
		res.Items[i].Lot, res.Items[i].Source = lot, src
	}
	writeJSON(w, 200, res)
}

func (s *Server) apiOpen(w http.ResponseWriter, r *http.Request, u *store.User) {
	var in media.SearchItem
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil || in.Identifier == "" {
		apiErr(w, 400, "lot, source and identifier are required")
		return
	}
	if _, ok := media.ParseLot(string(in.Lot)); !ok {
		apiErr(w, 400, "unknown lot")
		return
	}
	if in.Title == "" {
		in.Title = in.Identifier
	}
	id, err := s.Store.EnsurePartial(r.Context(), in)
	if err != nil {
		apiErr(w, 500, err.Error())
		return
	}
	m, _ := s.Store.Metadata(r.Context(), id)
	if m2, err := s.ensureDetails(r.Context(), m, false); err == nil {
		m = m2
	}
	writeJSON(w, 200, toAPIItem(m))
}

func (s *Server) apiItem(w http.ResponseWriter, r *http.Request, u *store.User) {
	ctx := r.Context()
	m, err := s.Store.Metadata(ctx, r.PathValue("id"))
	if err != nil {
		apiErr(w, 404, "not found")
		return
	}
	if m2, err := s.ensureDetails(ctx, m, false); err == nil {
		m = m2
	}
	hist, _ := s.Store.History(ctx, u.ID, m.ID)
	revs, _ := s.Store.EntityReviews(ctx, u.ID, "metadata", m.ID)
	var rs []apiReviewOut
	for _, rv := range revs {
		rs = append(rs, toAPIReview(rv))
	}
	writeJSON(w, 200, map[string]any{"item": toAPIItem(m), "history": hist, "reviews": rs})
}

func (s *Server) apiSeen(w http.ResponseWriter, r *http.Request, u *store.User) {
	m, err := s.Store.Metadata(r.Context(), r.PathValue("id"))
	if err != nil {
		apiErr(w, 404, "not found")
		return
	}
	var in struct {
		State      media.SeenState `json:"state"`
		Progress   float64         `json:"progress"`
		StartedOn  string          `json:"started_on"`
		FinishedOn string          `json:"finished_on"`
		Extra      store.SeenExtra `json:"extra"`
	}
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		apiErr(w, 400, "bad json")
		return
	}
	if !validState(in.State) {
		in.State = media.Completed
	}
	x := store.Seen{UserID: u.ID, MetadataID: m.ID, State: in.State, Progress: in.Progress, StartedOn: in.StartedOn, FinishedOn: in.FinishedOn, Extra: in.Extra}
	if x.Progress == 0 {
		x.Progress = store.ProgressFor(m, x.Extra)
	}
	id, err := s.Store.AddSeen(r.Context(), x)
	if err != nil {
		apiErr(w, 500, err.Error())
		return
	}
	writeJSON(w, 200, map[string]string{"id": id})
}

func (s *Server) apiMedia(w http.ResponseWriter, r *http.Request, u *store.User) {
	q := r.URL.Query()
	lot, ok := media.ParseLot(q.Get("lot"))
	if !ok {
		apiErr(w, 400, "lot is required")
		return
	}
	items, total, err := s.Store.UserMedia(r.Context(), u.ID, store.ListFilter{Lot: lot, Query: q.Get("q"), State: q.Get("state"),
		Sort: q.Get("sort"), Desc: q.Get("order") != "asc", Limit: min(max(atoi(q.Get("limit"), 50), 1), 500), Offset: atoi(q.Get("offset"), 0)})
	if err != nil {
		apiErr(w, 500, err.Error())
		return
	}
	type row struct {
		Item     apiItem  `json:"item"`
		State    string   `json:"state,omitempty"`
		Progress float64  `json:"progress"`
		Rating   *float64 `json:"rating"`
	}
	out := []row{}
	for _, it := range items {
		out = append(out, row{Item: toAPIItem(it.Metadata), State: it.State, Progress: it.Progress, Rating: it.Rating})
	}
	writeJSON(w, 200, map[string]any{"total": total, "items": out})
}

func (s *Server) apiReview(w http.ResponseWriter, r *http.Request, u *store.User) {
	var in struct {
		ID         string   `json:"id"`
		EntityLot  string   `json:"entity_lot"`
		EntityID   string   `json:"entity_id"`
		Rating     *float64 `json:"rating"` // 0..100
		Text       string   `json:"text"`
		IsSpoiler  bool     `json:"is_spoiler"`
		Visibility string   `json:"visibility"`
	}
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil || in.EntityID == "" {
		apiErr(w, 400, "entity_id is required")
		return
	}
	if in.EntityLot == "" {
		in.EntityLot = "metadata"
	}
	switch in.EntityLot {
	case "metadata", "metadata_group", "person", "collection":
	default:
		apiErr(w, 400, "entity_lot must be metadata, metadata_group, person or collection")
		return
	}
	if tooLong(in.Text, maxReviewLen) {
		apiErr(w, 400, "text is too long")
		return
	}
	if in.Rating == nil && strings.TrimSpace(in.Text) == "" {
		apiErr(w, 400, "rating or text is required")
		return
	}
	id, err := s.Store.SaveReview(r.Context(), store.Review{ID: in.ID, UserID: u.ID, EntityLot: in.EntityLot, EntityID: in.EntityID,
		Rating: in.Rating, Text: in.Text, IsSpoiler: in.IsSpoiler, Visibility: in.Visibility})
	if errors.Is(err, media.ErrNotFound) {
		apiErr(w, 404, "not found")
		return
	}
	if err != nil {
		apiErr(w, 500, err.Error())
		return
	}
	writeJSON(w, 200, map[string]string{"id": id})
}

func (s *Server) apiActivity(w http.ResponseWriter, r *http.Request, u *store.User) {
	feed, err := s.Store.RecentReviews(r.Context(), u.ID, min(max(atoi(r.URL.Query().Get("limit"), 30), 1), 200), atoi(r.URL.Query().Get("offset"), 0))
	if err != nil {
		apiErr(w, 500, err.Error())
		return
	}
	out := []map[string]any{}
	for _, a := range feed {
		out = append(out, map[string]any{"item": toAPIItem(a.Metadata), "review": toAPIReview(a.Review)})
	}
	writeJSON(w, 200, out)
}

func (s *Server) apiCollections(w http.ResponseWriter, r *http.Request, u *store.User) {
	cols, err := s.Store.Collections(r.Context(), u.ID)
	if err != nil {
		apiErr(w, 500, err.Error())
		return
	}
	out := []map[string]any{}
	for _, c := range cols {
		out = append(out, map[string]any{"id": c.ID, "name": c.Name, "system": c.System, "count": c.Count, "owner": c.OwnerName})
	}
	writeJSON(w, 200, out)
}

func (s *Server) apiCollectionAdd(w http.ResponseWriter, r *http.Request, u *store.User) {
	c, err := s.Store.Collection(r.Context(), r.PathValue("id"))
	if err != nil || !c.CanEdit(u.ID) {
		apiErr(w, 404, "not found")
		return
	}
	var in struct {
		EntityLot   string            `json:"entity_lot"`
		EntityID    string            `json:"entity_id"`
		Information map[string]string `json:"information"`
	}
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil || in.EntityID == "" {
		apiErr(w, 400, "entity_id is required")
		return
	}
	if in.EntityLot == "" {
		in.EntityLot = "metadata"
	}
	if err := s.Store.AddToCollection(r.Context(), u.ID, c.ID, strings.TrimSpace(in.EntityLot), in.EntityID, in.Information); err != nil {
		apiErr(w, 500, err.Error())
		return
	}
	writeJSON(w, 200, map[string]bool{"ok": true})
}
