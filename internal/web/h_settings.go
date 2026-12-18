package web

import (
	"errors"
	"net/http"
	"strings"

	"github.com/rurutheGeek/ikki/internal/i18n"
	"github.com/rurutheGeek/ikki/internal/media"
	"github.com/rurutheGeek/ikki/internal/store"
)

func (s *Server) settingsPage(w http.ResponseWriter, r *http.Request, u *store.User) {
	s.render(w, r, "settings", map[string]any{"Languages": i18n.Languages, "AllLots": media.Lots,
		"Scales": []store.ReviewScale{store.OutOfFive, store.OutOfTen, store.OutOfHundred, store.ThreePointSmiley}})
}

func (s *Server) preferencesPost(w http.ResponseWriter, r *http.Request, u *store.User) {
	r.ParseForm()
	p := u.Preferences
	p.Language = i18n.Normalize(r.FormValue("language"), s.Cfg.DefaultLang)
	switch v := r.FormValue("color_scheme"); v {
	case "light", "dark", "auto":
		p.ColorScheme = v
	}
	switch v := store.ReviewScale(r.FormValue("review_scale")); v {
	case store.OutOfFive, store.OutOfTen, store.OutOfHundred, store.ThreePointSmiley:
		p.ReviewScale = v
	}
	if r.FormValue("default_visibility") == "private" {
		p.DefaultVisibility = "private"
	} else {
		p.DefaultVisibility = "public"
	}
	p.ShowSpoilers = r.FormValue("show_spoilers") == "on"
	p.DisableNSFW = r.FormValue("disable_nsfw") == "on"
	enabled := map[string]bool{}
	for _, l := range r.Form["lots"] {
		enabled[l] = true
	}
	p.DisabledLots = nil
	for _, l := range media.Lots {
		if !enabled[string(l)] {
			p.DisabledLots = append(p.DisabledLots, l)
		}
	}
	n := &p.Notifications
	n.NewEpisode = r.FormValue("n_new_episode") == "on"
	n.StatusChanged = r.FormValue("n_status_changed") == "on"
	n.ReleaseDate = r.FormValue("n_release_date") == "on"
	n.NewReview = r.FormValue("n_new_review") == "on"
	n.ReviewReply = r.FormValue("n_review_reply") == "on"
	n.ReminderDue = r.FormValue("n_reminder_due") == "on"
	if err := s.Store.SetPreferences(r.Context(), u.ID, p); err != nil {
		s.serverError(w, r, err)
		return
	}
	setFlash(w, "flash.saved")
	back(w, r, "/settings")
}

func (s *Server) profilePost(w http.ResponseWriter, r *http.Request, u *store.User) {
	name := strings.TrimSpace(r.FormValue("name"))
	if name == "" {
		setFlash(w, "auth.name_required")
	} else if err := s.Store.SetUserName(r.Context(), u.ID, name); errors.Is(err, store.ErrNameTaken) {
		setFlash(w, "auth.name_taken")
	} else if err != nil {
		s.serverError(w, r, err)
		return
	} else {
		setFlash(w, "flash.saved")
	}
	back(w, r, "/settings")
}

func (s *Server) passwordPost(w http.ResponseWriter, r *http.Request, u *store.User) {
	if u.HasPassword {
		if _, err := s.Store.Login(r.Context(), u.Name, r.FormValue("current")); err != nil {
			setFlash(w, "auth.invalid")
			back(w, r, "/settings")
			return
		}
	}
	pw := r.FormValue("password")
	switch {
	case len(pw) < 8:
		setFlash(w, "auth.password_short")
	case pw != r.FormValue("password2"):
		setFlash(w, "auth.password_mismatch")
	default:
		if err := s.Store.SetPassword(r.Context(), u.ID, pw); err != nil {
			s.serverError(w, r, err)
			return
		}
		setFlash(w, "flash.saved")
	}
	back(w, r, "/settings")
}

func (s *Server) usersPage(w http.ResponseWriter, r *http.Request, u *store.User) {
	users, err := s.Store.Users(r.Context())
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	s.render(w, r, "users", map[string]any{"All": users})
}

func (s *Server) userCreate(w http.ResponseWriter, r *http.Request, u *store.User) {
	name := strings.TrimSpace(r.FormValue("name"))
	pw := r.FormValue("password")
	if name == "" || len(pw) < 8 {
		setFlash(w, "auth.password_short")
		back(w, r, "/settings/users")
		return
	}
	if _, err := s.Store.CreateUser(r.Context(), name, pw, "", s.Cfg.DefaultLang); errors.Is(err, store.ErrNameTaken) {
		setFlash(w, "auth.name_taken")
	} else if err != nil {
		s.serverError(w, r, err)
		return
	} else {
		setFlash(w, "flash.saved")
	}
	back(w, r, "/settings/users")
}

func (s *Server) userUpdate(w http.ResponseWriter, r *http.Request, u *store.User) {
	id := r.PathValue("id")
	if id == u.ID {
		setFlash(w, "users.cannot_change_self")
		back(w, r, "/settings/users")
		return
	}
	ctx := r.Context()
	var err error
	switch r.FormValue("action") {
	case "make_admin":
		err = s.Store.SetUserAdmin(ctx, id, true)
	case "remove_admin":
		err = s.Store.SetUserAdmin(ctx, id, false)
	case "disable":
		err = s.Store.SetUserDisabled(ctx, id, true)
	case "enable":
		err = s.Store.SetUserDisabled(ctx, id, false)
	case "reset_password":
		if pw := r.FormValue("password"); len(pw) >= 8 {
			err = s.Store.SetPassword(ctx, id, pw)
		} else {
			setFlash(w, "auth.password_short")
			back(w, r, "/settings/users")
			return
		}
	case "delete":
		err = s.Store.DeleteUser(ctx, id)
	}
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	setFlash(w, "flash.saved")
	back(w, r, "/settings/users")
}
