package web

import (
	"errors"
	"net/http"
	"strings"

	"github.com/rurutheGeek/ikki/internal/auth"
	"github.com/rurutheGeek/ikki/internal/i18n"
	"github.com/rurutheGeek/ikki/internal/store"
)

// signupAllowed says whether a password account may be made. With password
// login off there is none, not even the first one: the first person to sign
// in through OIDC becomes the admin instead.
func (s *Server) signupAllowed(r *http.Request) bool {
	if s.Cfg.LocalAuthDisabled {
		return false
	}
	n, _ := s.Store.CountUsers(r.Context())
	return n == 0 || !s.Cfg.DisableSignup
}

func (s *Server) authData(r *http.Request, extra map[string]any) map[string]any {
	d := map[string]any{
		"Next":          r.FormValue("next"),
		"SignupAllowed": s.signupAllowed(r),
		"LocalAuth":     !s.Cfg.LocalAuthDisabled,
		// offered once someone has one
		"Passkey":   s.webAuthn() != nil && s.Store.AnyPasskey(r.Context()),
		"OIDC":      s.Cfg.OIDCEnabled(),
		"OIDCLabel": s.Cfg.OIDC.ButtonLabel,
		"Languages": i18n.Languages,
	}
	for k, v := range extra {
		d[k] = v
	}
	return d
}

func (s *Server) loginPage(w http.ResponseWriter, r *http.Request) {
	if UserFrom(r.Context()) != nil {
		http.Redirect(w, r, "/", http.StatusSeeOther)
		return
	}
	if n, _ := s.Store.CountUsers(r.Context()); n == 0 && s.signupAllowed(r) {
		http.Redirect(w, r, "/auth/signup", http.StatusSeeOther)
		return
	}
	s.render(w, r, "login", s.authData(r, nil))
}

func (s *Server) loginPost(w http.ResponseWriter, r *http.Request) {
	if s.Cfg.LocalAuthDisabled {
		s.errorPage(w, r, http.StatusForbidden, "error.forbidden")
		return
	}
	name := r.FormValue("name")
	if !s.logins.Try(name) {
		w.WriteHeader(http.StatusTooManyRequests)
		s.render(w, r, "login", s.authData(r, map[string]any{"Error": "auth.too_many", "Name": name}))
		return
	}
	u, err := s.Store.Login(r.Context(), name, r.FormValue("password"))
	if err != nil {
		w.WriteHeader(http.StatusUnauthorized)
		s.render(w, r, "login", s.authData(r, map[string]any{"Error": "auth.invalid", "Name": name}))
		return
	}
	s.logins.Succeed(name)
	_, on, _, err := s.Store.TOTP(r.Context(), u.ID)
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	if on { // the password alone is not enough for this account
		s.askCode(w, r, u)
		return
	}
	s.startSession(w, r, u)
}

func (s *Server) startSession(w http.ResponseWriter, r *http.Request, u *store.User) {
	if err := s.newSession(w, r, u); err != nil {
		s.serverError(w, r, err)
		return
	}
	back(w, r, "/")
}

// newSession signs the browser in.
func (s *Server) newSession(w http.ResponseWriter, r *http.Request, u *store.User) error {
	token, err := auth.CreateSession(r.Context(), s.Store.DB, u.ID, r.UserAgent())
	if err != nil {
		return err
	}
	auth.PurgeExpired(r.Context(), s.Store.DB)
	s.setSession(w, token)
	return nil
}

func (s *Server) signupPage(w http.ResponseWriter, r *http.Request) {
	if !s.signupAllowed(r) {
		s.errorPage(w, r, http.StatusForbidden, "auth.signup_disabled")
		return
	}
	n, _ := s.Store.CountUsers(r.Context())
	s.render(w, r, "signup", s.authData(r, map[string]any{"First": n == 0}))
}

func (s *Server) signupPost(w http.ResponseWriter, r *http.Request) {
	if !s.signupAllowed(r) {
		s.errorPage(w, r, http.StatusForbidden, "auth.signup_disabled")
		return
	}
	name := strings.TrimSpace(r.FormValue("name"))
	pw := r.FormValue("password")
	fail := func(key string) {
		w.WriteHeader(http.StatusBadRequest)
		n, _ := s.Store.CountUsers(r.Context())
		s.render(w, r, "signup", s.authData(r, map[string]any{"Error": key, "Name": name, "First": n == 0}))
	}
	if name == "" || len([]rune(name)) > maxNameLen {
		fail("auth.name_required")
		return
	}
	if len(pw) < 8 {
		fail("auth.password_short")
		return
	}
	if pw != r.FormValue("password2") {
		fail("auth.password_mismatch")
		return
	}
	u, err := s.Store.CreateUser(r.Context(), name, pw, "", s.lang(r))
	if errors.Is(err, store.ErrNameTaken) {
		fail("auth.name_taken")
		return
	}
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	s.startSession(w, r, u)
}

func (s *Server) logout(w http.ResponseWriter, r *http.Request) {
	if c, err := r.Cookie(sessionCookie); err == nil {
		auth.DeleteSession(r.Context(), s.Store.DB, c.Value)
	}
	s.clearSession(w)
	http.Redirect(w, r, "/auth/login", http.StatusSeeOther)
}

func (s *Server) setLanguage(w http.ResponseWriter, r *http.Request) {
	lang := i18n.Normalize(r.FormValue("lang"), s.Cfg.DefaultLang)
	http.SetCookie(w, &http.Cookie{Name: "ikki_lang", Value: lang, Path: "/", MaxAge: 365 * 24 * 3600, SameSite: http.SameSiteLaxMode})
	if u := UserFrom(r.Context()); u != nil {
		u.Preferences.Language = lang
		s.Store.SetPreferences(r.Context(), u.ID, u.Preferences)
	}
	back(w, r, "/")
}
