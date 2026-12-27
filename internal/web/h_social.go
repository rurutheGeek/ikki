package web

import (
	"errors"
	"net/http"
	"net/url"

	"github.com/rurutheGeek/ikki/internal/store"
)

func (s *Server) dashboard(w http.ResponseWriter, r *http.Request, u *store.User) {
	ctx := r.Context()
	inProg, _ := s.Store.InProgress(ctx, u.ID, 12)
	works := make([]*store.Metadata, len(inProg))
	for i := range inProg {
		works[i] = inProg[i].Metadata
	}
	upcoming, _ := s.Store.Upcoming(ctx, u.ID, 12)
	feed, _ := s.Store.RecentReviews(ctx, u.ID, store.FeedFilter{Limit: 10})
	sums, _ := s.Store.Summaries(ctx, u.ID)
	s.render(w, r, "dashboard", map[string]any{"InProgress": s.cards(ctx, u, works), "Upcoming": upcoming, "Feed": feed, "Summaries": sums})
}

func (s *Server) activity(w http.ResponseWriter, r *http.Request, u *store.User) {
	pg := max(atoi(r.URL.Query().Get("page"), 1), 1)
	f := store.FeedFilter{UserID: r.URL.Query().Get("user"), Limit: pageSize, Offset: (pg - 1) * pageSize}
	feed, _ := s.Store.RecentReviews(r.Context(), u.ID, f)
	total := s.Store.CountRecentReviews(r.Context(), u.ID, f)
	base := "/activity?"
	if f.UserID != "" {
		base += "user=" + url.QueryEscape(f.UserID) + "&"
	}
	s.render(w, r, "activity", map[string]any{"Feed": feed, "Who": f.UserID, "Base": base, "Page": pg, "Pages": (total + pageSize - 1) / pageSize})
}

func (s *Server) compare(w http.ResponseWriter, r *http.Request, u *store.User) {
	users, _ := s.Store.Users(r.Context())
	other := r.URL.Query().Get("user")
	if other == "" {
		for _, x := range users {
			if x.ID != u.ID {
				other = x.ID
				break
			}
		}
	}
	var diffs []store.RatingDiff
	if other != "" && other != u.ID {
		diffs, _ = s.Store.RatingDifferences(r.Context(), u.ID, other, 100)
	}
	s.render(w, r, "compare", map[string]any{"Other": other, "Diffs": diffs})
}

func (s *Server) reviewSave(w http.ResponseWriter, r *http.Request, u *store.User) {
	rv := store.Review{
		ID: r.FormValue("id"), EntityLot: r.FormValue("entity_lot"), EntityID: r.FormValue("entity_id"),
		Rating: RatingFromInput(u.Preferences.ReviewScale, r.FormValue("rating")),
		Text:   r.FormValue("text"), IsSpoiler: r.FormValue("is_spoiler") == "on", Visibility: r.FormValue("visibility"),
		Extra: store.ReviewExtra{Season: atoi(r.FormValue("season"), 0), Episode: atoi(r.FormValue("episode"), 0),
			Chapter: atof(r.FormValue("chapter")), PodcastEpisode: atoi(r.FormValue("podcast_episode"), 0)},
	}
	if r.FormValue("own") != "" { // the text on a work's page; the stars are set on their own
		if old, err := s.Store.RatedReview(r.Context(), u.ID, rv.EntityID); err != nil {
			s.serverError(w, r, err)
			return
		} else if old != nil {
			rv.ID, rv.Rating, rv.Extra = old.ID, old.Rating, old.Extra
		}
	}
	_, err := s.saveReview(r.Context(), u, rv)
	switch {
	case errors.Is(err, errBadLot):
		s.errorPage(w, r, http.StatusBadRequest, "error.bad_request")
		return
	case errors.Is(err, errTooLong):
		setFlash(w, "error.too_long")
	case errors.Is(err, errEmpty):
		setFlash(w, "flash.review_empty")
	case err != nil:
		s.serverError(w, r, err)
		return
	default:
		setFlash(w, "flash.saved")
	}
	back(w, r, "/")
}

func (s *Server) reviewDelete(w http.ResponseWriter, r *http.Request, u *store.User) {
	if err := s.Store.DeleteReview(r.Context(), u.ID, r.PathValue("id")); err != nil {
		s.serverError(w, r, err)
		return
	}
	setFlash(w, "flash.deleted")
	back(w, r, "/")
}

func (s *Server) commentAdd(w http.ResponseWriter, r *http.Request, u *store.User) {
	rv, err := s.Store.Review(r.Context(), r.PathValue("id"))
	if err != nil || !rv.CanSee(u.ID) {
		s.errorPage(w, r, http.StatusNotFound, "error.not_found")
		return
	}
	_, err = s.addComment(r.Context(), u, rv, r.FormValue("text"))
	switch {
	case errors.Is(err, errTooLong):
		setFlash(w, "error.too_long")
	case errors.Is(err, errEmpty):
	case err != nil:
		s.serverError(w, r, err)
		return
	}
	back(w, r, "/")
}

func (s *Server) commentDelete(w http.ResponseWriter, r *http.Request, u *store.User) {
	s.Store.DeleteComment(r.Context(), u.ID, r.PathValue("id"))
	back(w, r, "/")
}

func (s *Server) commentLike(w http.ResponseWriter, r *http.Request, u *store.User) {
	s.Store.ToggleCommentLike(r.Context(), u.ID, r.PathValue("id"))
	back(w, r, "/")
}
