package web

import (
	"net/http"

	"github.com/rurutheGeek/ikki/internal/media"
	"github.com/rurutheGeek/ikki/internal/store"
)

// userPage lists what one person reviewed, so that others can look through it.
func (s *Server) userPage(w http.ResponseWriter, r *http.Request, u *store.User) {
	ctx, q := r.Context(), r.URL.Query()
	who, err := s.Store.User(ctx, r.PathValue("id"))
	if err != nil {
		s.errorPage(w, r, http.StatusNotFound, "error.not_found")
		return
	}
	pg := max(atoi(q.Get("page"), 1), 1)
	lot, _ := media.ParseLot(q.Get("lot"))
	f := store.RatedFilter{Lot: lot, Unrecorded: q.Get("new") != "" && who.ID != u.ID, ByRating: q.Get("sort") == "rating",
		Limit: pageSize, Offset: (pg - 1) * pageSize}
	rated, total, err := s.Store.RatedWorks(ctx, u.ID, who.ID, f)
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	lots, err := s.Store.RatedLots(ctx, u.ID, who.ID)
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	works := make([]*store.Metadata, len(rated))
	for i, x := range rated {
		works[i] = x.Metadata
	}
	items := s.cards(ctx, u, works)
	if who.ID != u.ID { // this person's rating, whoever else rated it
		for i, x := range rated {
			works[i].Others = nil
			if x.Rating != nil {
				works[i].Others = []store.OtherRating{{UserID: who.ID, UserName: who.Name, Rating: *x.Rating}}
			}
		}
	}
	var reviews []store.ActivityItem // what they wrote, above the works, until the works are narrowed down
	var following []*store.Person
	if len(q) == 0 {
		if following, err = s.Store.Following(ctx, who.ID); err != nil {
			s.serverError(w, r, err)
			return
		}
		following = following[:min(len(following), 8)]
		reviews, _ = s.Store.RecentReviews(ctx, u.ID, store.FeedFilter{UserID: who.ID, WithText: true, Limit: 4})
	}
	s.render(w, r, "user", map[string]any{"Who": who, "Reviews": reviews, "Following": following, "Items": items, "Total": total, "Lots": lots, "Filter": f, "Query": q,
		"Page": pg, "Pages": (total + pageSize - 1) / pageSize})
}
