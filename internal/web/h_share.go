package web

import (
	"net/http"
	"strings"
	"time"

	"github.com/rurutheGeek/ikki/internal/store"
)

func (s *Server) sharingPage(w http.ResponseWriter, r *http.Request, u *store.User) {
	links, _ := s.Store.AccessLinks(r.Context(), u.ID)
	tokens, _ := s.Store.APITokens(r.Context(), u.ID)
	s.render(w, r, "sharing", map[string]any{"Links": links, "Tokens": tokens, "NewLink": r.URL.Query().Get("link"),
		"NewToken": takeSecret(w, r), "BaseURL": s.Cfg.BaseURL})
}

// secrets are shown once after creation via a short-lived cookie.
func putSecret(w http.ResponseWriter, v string) {
	http.SetCookie(w, &http.Cookie{Name: "ikki_secret", Value: v, Path: "/settings/sharing", MaxAge: 60, HttpOnly: true, SameSite: http.SameSiteStrictMode})
}

func takeSecret(w http.ResponseWriter, r *http.Request) string {
	c, err := r.Cookie("ikki_secret")
	if err != nil {
		return ""
	}
	http.SetCookie(w, &http.Cookie{Name: "ikki_secret", Value: "", Path: "/settings/sharing", MaxAge: -1})
	return c.Value
}

func (s *Server) sharingPost(w http.ResponseWriter, r *http.Request, u *store.User) {
	ctx := r.Context()
	switch r.FormValue("action") {
	case "create_link":
		var ttl time.Duration
		if d := atoi(r.FormValue("days"), 0); d > 0 {
			ttl = time.Duration(d) * 24 * time.Hour
		}
		tok, err := s.Store.CreateAccessLink(ctx, u.ID, strings.TrimSpace(r.FormValue("name")), ttl)
		if err != nil {
			s.serverError(w, r, err)
			return
		}
		putSecret(w, s.Cfg.BaseURL+"/share/"+tok)
	case "revoke_link":
		s.Store.RevokeAccessLink(ctx, u.ID, r.FormValue("id"))
	case "create_token":
		tok, err := s.Store.CreateAPIToken(ctx, u.ID, strings.TrimSpace(r.FormValue("name")))
		if err != nil {
			s.serverError(w, r, err)
			return
		}
		putSecret(w, tok)
	case "delete_token":
		s.Store.DeleteAPIToken(ctx, u.ID, r.FormValue("id"))
	}
	http.Redirect(w, r, "/settings/sharing", http.StatusSeeOther)
}

// sharePage is the public read-only profile behind an access link.
func (s *Server) sharePage(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	uid := s.Store.AccessLinkUser(ctx, r.PathValue("token"))
	if uid == "" {
		s.errorPage(w, r, http.StatusNotFound, "error.not_found")
		return
	}
	owner, err := s.Store.User(ctx, uid)
	if err != nil {
		s.errorPage(w, r, http.StatusNotFound, "error.not_found")
		return
	}
	inProg, _ := s.Store.InProgress(ctx, uid, 24)
	reviews, _ := s.Store.UserPublicReviews(ctx, uid, 50)
	sums, _ := s.Store.Summaries(ctx, uid)
	w.Header().Set("X-Robots-Tag", "noindex")
	s.render(w, r, "share", map[string]any{"Owner": owner, "InProgress": inProg, "Reviews": reviews, "Summaries": sums})
}
