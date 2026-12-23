package web

import (
	"bytes"
	"context"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/rurutheGeek/ikki/internal/media"
	"github.com/rurutheGeek/ikki/internal/store"
)

// How many works a row of the search of everything shows.
const searchRowLen = 12

// searchLots are the kinds the search of everything asks the sources for: those
// the user has not hidden, the ones they record most first.
func (s *Server) searchLots(ctx context.Context, u *store.User) []media.Lot {
	enabled := s.Registry.EnabledLots()
	var lots []media.Lot
	for _, l := range shownLots(u) {
		if slices.Contains(enabled, l) && len(s.Registry.SourcesFor(l)) > 0 {
			lots = append(lots, l)
		}
	}
	count := map[media.Lot]int{}
	sums, _ := s.Store.Summaries(ctx, u.ID)
	for _, x := range sums {
		count[x.Lot] = x.Count
	}
	slices.SortStableFunc(lots, func(a, b media.Lot) int { return count[b] - count[a] })
	return lots
}

// searchPage searches the user's own works of every kind. The page then asks
// for the sources' answers one kind at a time (searchPart).
func (s *Server) searchPage(w http.ResponseWriter, r *http.Request, u *store.User) {
	ctx, q := r.Context(), strings.TrimSpace(r.URL.Query().Get("q"))
	data := map[string]any{"Q": q}
	if q != "" {
		items, total, err := s.Store.UserMedia(ctx, u.ID, store.ListFilter{Query: q, Desc: true, Limit: 2 * searchRowLen})
		if err != nil {
			s.serverError(w, r, err)
			return
		}
		s.Store.AddMemos(ctx, u.ID, items)
		s.addOthers(ctx, u, items)
		data["Items"], data["Total"], data["Lots"] = items, total, s.searchLots(ctx, u)
	}
	s.render(w, r, "search", data)
}

// searchPart is one kind's row of the search of everything; nothing found is 204.
func (s *Server) searchPart(w http.ResponseWriter, r *http.Request, u *store.User) {
	lot, ok := media.ParseLot(r.PathValue("lot"))
	q := strings.TrimSpace(r.URL.Query().Get("q"))
	if !ok || q == "" || len(s.Registry.SourcesFor(lot)) == 0 {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	src := s.Registry.SourcesFor(lot)[0]
	p, _ := s.Registry.Get(src)
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()
	res, err := p.Search(ctx, lot, q, 1)
	if err != nil {
		s.Log.Warn("search failed", "source", src, "err", err)
	} else if len(res.Items) == 0 {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	rows := s.searchRows(r.Context(), u, lot, src, res.Items[:min(len(res.Items), searchRowLen)])
	s.loadTemplates()
	var buf bytes.Buffer
	if err := s.pages["search"].ExecuteTemplate(&buf, "search_part", map[string]any{"Lang": s.lang(r), "Lot": lot, "Q": q, "Results": rows,
		"Failed": err != nil, "Scale": u.Preferences.ReviewScale}); err != nil {
		s.serverError(w, r, err)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	buf.WriteTo(w)
}
