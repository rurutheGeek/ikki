package web

import (
	"errors"
	"net/http"
	"slices"
	"strings"

	"github.com/rurutheGeek/ikki/internal/auth"
	"github.com/rurutheGeek/ikki/internal/i18n"
	"github.com/rurutheGeek/ikki/internal/media"
	"github.com/rurutheGeek/ikki/internal/store"
)

func (s *Server) settingsPage(w http.ResponseWriter, r *http.Request, u *store.User) {
	s.render(w, r, "settings", map[string]any{"Languages": i18n.Languages, "AllLots": offeredLots(u),
		"MenuTop": menuItems(u, "top"), "MenuLibrary": menuItems(u, "library"),
		"LocalAuth": !s.Cfg.LocalAuthDisabled,
		"Scales":    []store.ReviewScale{store.OutOfFive, store.OutOfTen, store.OutOfHundred, store.ThreePointSmiley}})
}

// offeredLots are the kinds a user turns on and off in the settings.
func offeredLots(u *store.User) []media.Lot {
	return slices.DeleteFunc(media.AllLots(), func(l media.Lot) bool { return !u.Preferences.LotOffered(l) })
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
	offered := offeredLots(u) // one the form did not ask about stays as it was
	p.DisabledLots = slices.DeleteFunc(slices.Clone(p.DisabledLots), func(l media.Lot) bool { return slices.Contains(offered, l) })
	for _, l := range offered {
		if !enabled[string(l)] {
			p.DisabledLots = append(p.DisabledLots, l)
		}
	}
	p.HiddenMenu = hiddenMenu(r.Form["menu"])
	n := &p.Notifications
	n.NewEpisode = r.FormValue("n_new_episode") == "on"
	n.StatusChanged = r.FormValue("n_status_changed") == "on"
	n.ReleaseDate = r.FormValue("n_release_date") == "on"
	n.NewReview = r.FormValue("n_new_review") == "on"
	n.NewWork = r.FormValue("n_new_work") == "on"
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
	if name == "" || len([]rune(name)) > maxNameLen {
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
	if key := s.checkPassword(r, u); key != "" {
		setFlash(w, key)
		back(w, r, "/settings")
		return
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
		s.codes.dropIf(func(c codeLogin) bool { return c.UserID == u.ID })
		keep := ""
		if c, err := r.Cookie(sessionCookie); err == nil {
			keep = c.Value
		}
		auth.DeleteOtherSessions(r.Context(), s.Store.DB, u.ID, keep) // log out other devices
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
	protected, err := s.Store.Protected(r.Context())
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	s.render(w, r, "users", map[string]any{"All": users, "Protected": protected})
}

func (s *Server) userCreate(w http.ResponseWriter, r *http.Request, u *store.User) {
	name := strings.TrimSpace(r.FormValue("name"))
	pw := r.FormValue("password")
	if name == "" || len([]rune(name)) > maxNameLen || len(pw) < 8 {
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
			if err = s.Store.SetPassword(ctx, id, pw); err == nil {
				s.codes.dropIf(func(c codeLogin) bool { return c.UserID == id })
				err = auth.DeleteOtherSessions(ctx, s.Store.DB, id, "")
			}
		} else {
			setFlash(w, "auth.password_short")
			back(w, r, "/settings/users")
			return
		}
	case "reset_protection":
		err = s.Store.ResetProtection(ctx, id)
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
