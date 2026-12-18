package web

import (
	"net/http"
	"strings"

	"github.com/rurutheGeek/ikki/internal/store"
)

func (s *Server) dashboard(w http.ResponseWriter, r *http.Request, u *store.User) {
	ctx := r.Context()
	inProg, _ := s.Store.InProgress(ctx, u.ID, 12)
	upcoming, _ := s.Store.Upcoming(ctx, u.ID, 12)
	feed, _ := s.Store.RecentReviews(ctx, u.ID, 10, 0)
	sums, _ := s.Store.Summaries(ctx, u.ID)
	s.render(w, r, "dashboard", map[string]any{"InProgress": inProg, "Upcoming": upcoming, "Feed": feed, "Summaries": sums})
}

func (s *Server) activity(w http.ResponseWriter, r *http.Request, u *store.User) {
	pg := max(atoi(r.URL.Query().Get("page"), 1), 1)
	feed, _ := s.Store.RecentReviews(r.Context(), u.ID, pageSize+1, (pg-1)*pageSize)
	hasNext := len(feed) > pageSize
	if hasNext {
		feed = feed[:pageSize]
	}
	s.render(w, r, "activity", map[string]any{"Feed": feed, "Page": pg, "HasNext": hasNext})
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
	lot := r.FormValue("entity_lot")
	if lot == "" {
		lot = "metadata"
	}
	switch lot {
	case "metadata", "metadata_group", "person", "collection":
	default:
		s.errorPage(w, r, http.StatusBadRequest, "error.bad_request")
		return
	}
	rv := store.Review{
		ID: r.FormValue("id"), UserID: u.ID, EntityLot: lot, EntityID: r.FormValue("entity_id"),
		Rating: RatingFromInput(u.Preferences.ReviewScale, r.FormValue("rating")),
		Text:   r.FormValue("text"), IsSpoiler: r.FormValue("is_spoiler") == "on", Visibility: r.FormValue("visibility"),
		Extra: store.ReviewExtra{Season: atoi(r.FormValue("season"), 0), Episode: atoi(r.FormValue("episode"), 0),
			Chapter: atof(r.FormValue("chapter")), PodcastEpisode: atoi(r.FormValue("podcast_episode"), 0)},
	}
	if tooLong(rv.Text, maxReviewLen) {
		setFlash(w, "error.too_long")
		back(w, r, "/")
		return
	}
	if rv.EntityID == "" || (rv.Rating == nil && strings.TrimSpace(rv.Text) == "") {
		setFlash(w, "flash.review_empty")
		back(w, r, "/")
		return
	}
	isNew := rv.ID == ""
	if _, err := s.Store.SaveReview(r.Context(), rv); err != nil {
		s.serverError(w, r, err)
		return
	}
	if isNew && rv.Visibility != "private" && rv.EntityLot == "metadata" && s.Notify != nil {
		for _, uid := range s.Store.Trackers(r.Context(), rv.EntityID) {
			if uid != u.ID {
				s.Notify(r.Context(), uid, "new_review", u.Name, rv.EntityID)
			}
		}
	}
	setFlash(w, "flash.saved")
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
	text := strings.TrimSpace(r.FormValue("text"))
	if text == "" {
		back(w, r, "/")
		return
	}
	if tooLong(text, maxCommentLen) {
		setFlash(w, "error.too_long")
		back(w, r, "/")
		return
	}
	if _, err := s.Store.AddComment(r.Context(), u.ID, rv.ID, text); err != nil {
		s.serverError(w, r, err)
		return
	}
	if s.Notify != nil && rv.UserID != u.ID {
		s.Notify(r.Context(), rv.UserID, "review_reply", u.Name, rv.EntityID)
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
