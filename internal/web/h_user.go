package web

import (
	"context"
	"net/http"
	"slices"

	"github.com/rurutheGeek/ikki/internal/media"
	"github.com/rurutheGeek/ikki/internal/store"
)

// userPage is what one person thinks of the works they know: the numbers, and
// in tabs the works, what they wrote, and whom they follow. The first two show
// the same reviews, so both have the same filters and keep them.
func (s *Server) userPage(w http.ResponseWriter, r *http.Request, u *store.User) {
	ctx, q := r.Context(), r.URL.Query()
	who, err := s.Store.User(ctx, r.PathValue("id"))
	if err != nil {
		s.errorPage(w, r, http.StatusNotFound, "error.not_found")
		return
	}
	sum, err := s.Store.ReviewSummary(ctx, u.ID, who.ID)
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	people, err := s.Store.Following(ctx, who.ID)
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	pg := max(atoi(q.Get("page"), 1), 1)
	lot, _ := media.ParseLot(q.Get("lot"))
	f := store.ReviewFilter{Lot: lot, Stars: q.Get("stars"), Genre: q.Get("genre"), Query: q.Get("q"),
		Unrecorded: q.Get("new") != "" && who.ID != u.ID, Sort: q.Get("sort")}
	d := map[string]any{"Who": who, "Sum": sum, "MaxStars": max(1, slices.Max(sum.Stars[:])), "Following": people, "Filter": f, "Query": q, "Page": pg}
	var total int
	tab, lots := q.Get("tab"), sum.ByLot
	switch tab {
	case "following":
		d["Coming"], err = s.coming(ctx, u, who.ID)
	case "reviews":
		lots = sum.TextLot
		ff := store.FeedFilter{ReviewFilter: f, UserID: who.ID, WithText: true, Limit: pageSize, Offset: (pg - 1) * pageSize}
		total = s.Store.CountRecentReviews(ctx, u.ID, ff)
		d["Reviews"], err = s.Store.RecentReviews(ctx, u.ID, ff)
	default:
		tab = "works"
		d["Items"], total, err = s.ratedCards(ctx, u, who, store.RatedFilter{ReviewFilter: f, Limit: pageSize, Offset: (pg - 1) * pageSize})
	}
	if err == nil && tab != "following" && u.Preferences.PluginOn("genres") {
		d["Genres"], err = s.Store.ReviewedGenres(ctx, u.ID, who.ID)
	}
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	if lot != "" && !slices.ContainsFunc(lots, func(l store.LotCount) bool { return l.Lot == lot }) {
		lots = append(slices.Clone(lots), store.LotCount{Lot: lot}) // so that it can be turned off
	}
	d["Tab"], d["Lots"], d["Total"], d["Pages"] = tab, lots, total, (total+pageSize-1)/pageSize
	d["All"] = map[string]int{"reviews": sum.Texts, "works": sum.Works}[tab]
	s.render(w, r, "user", d)
}

// ratedCards are the works a person reviewed as cards for the viewer. On the
// page of somebody else they show that person's rating, whoever else rated it.
func (s *Server) ratedCards(ctx context.Context, u, who *store.User, f store.RatedFilter) ([]store.UserMediaItem, int, error) {
	rated, total, err := s.Store.RatedWorks(ctx, u.ID, who.ID, f)
	if err != nil {
		return nil, 0, err
	}
	works := make([]*store.Metadata, len(rated))
	for i, x := range rated {
		works[i] = x.Metadata
	}
	items := s.cards(ctx, u, works)
	if who.ID != u.ID {
		for i, x := range rated {
			works[i].Others = nil
			if x.Rating != nil {
				works[i].Others = []store.OtherRating{{UserID: who.ID, UserName: who.Name, Rating: *x.Rating}}
			}
		}
	}
	return items, total, nil
}
