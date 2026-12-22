package web

import (
	"encoding/base64"
	"fmt"
	"html/template"
	"net/http"
	"net/url"
	"time"

	"rsc.io/qr"

	"github.com/rurutheGeek/ikki/internal/auth"
	"github.com/rurutheGeek/ikki/internal/store"
)

// The second step of a password login, and the page where people set it up.
// Both exist only while password login does: with OpenID Connect the identity
// provider is in charge of this.

const (
	codeCookie   = "ikki_code"
	maxCodeTries = 5 // then the password is asked again
)

type codeLogin struct{ UserID string }

func (s *Server) setCodeCookie(w http.ResponseWriter, token string, maxAge int) {
	http.SetCookie(w, &http.Cookie{Name: codeCookie, Value: token, Path: "/auth", HttpOnly: true,
		Secure: s.Cfg.SecureCookies, SameSite: http.SameSiteStrictMode, MaxAge: maxAge})
}

// askCode sends someone whose password was right on to the code.
func (s *Server) askCode(w http.ResponseWriter, r *http.Request, u *store.User) {
	s.setCodeCookie(w, s.codes.put(codeLogin{u.ID}), int(pendingTTL.Seconds()))
	to := "/auth/code"
	if next := r.FormValue("next"); next != "" {
		to += "?next=" + url.QueryEscape(next)
	}
	http.Redirect(w, r, to, http.StatusSeeOther)
}

func (s *Server) codeToken(r *http.Request) (string, codeLogin, bool) {
	c, err := r.Cookie(codeCookie)
	if err != nil || s.Cfg.LocalAuthDisabled {
		return "", codeLogin{}, false
	}
	l, ok := s.codes.get(c.Value)
	return c.Value, l, ok
}

func (s *Server) codePage(w http.ResponseWriter, r *http.Request) {
	if _, _, ok := s.codeToken(r); !ok {
		http.Redirect(w, r, "/auth/login", http.StatusSeeOther)
		return
	}
	s.render(w, r, "code", map[string]any{"Next": r.FormValue("next")})
}

func (s *Server) codePost(w http.ResponseWriter, r *http.Request) {
	token, login, ok := s.codeToken(r)
	if !ok {
		http.Redirect(w, r, "/auth/login", http.StatusSeeOther)
		return
	}
	ctx := r.Context()
	u, err := s.Store.User(ctx, login.UserID)
	if err != nil || u.IsDisabled {
		s.codes.drop(token)
		http.Redirect(w, r, "/auth/login", http.StatusSeeOther)
		return
	}
	fail := func(code int, key string) {
		w.WriteHeader(code)
		s.render(w, r, "code", map[string]any{"Next": r.FormValue("next"), "Error": key})
	}
	input := auth.NormalizeCode(r.PostFormValue("code"))
	good := false
	if len(input) == 6 {
		if !s.codeFails.Try(u.ID) {
			fail(http.StatusTooManyRequests, "auth.code_locked")
			return
		}
		good, err = s.useTOTP(r, u.ID, input)
	} else if input != "" { // a recovery code: too long to guess, so never locked
		good, err = s.Store.UseRecoveryCode(ctx, u.ID, auth.HashToken(input))
	}
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	if !good {
		if s.codes.fail(token, maxCodeTries) {
			s.setCodeCookie(w, "", -1)
			setFlash(w, "auth.code_again")
			http.Redirect(w, r, "/auth/login", http.StatusSeeOther)
			return
		}
		fail(http.StatusUnauthorized, "auth.code_invalid")
		return
	}
	if _, ok := s.codes.take(token); !ok { // another request was first
		http.Redirect(w, r, "/auth/login", http.StatusSeeOther)
		return
	}
	s.codeFails.Succeed(u.ID)
	s.setCodeCookie(w, "", -1)
	s.startSession(w, r, u)
}

// useTOTP checks a code from the app and spends it.
func (s *Server) useTOTP(r *http.Request, userID, code string) (bool, error) {
	secret, on, last, err := s.Store.TOTP(r.Context(), userID)
	if err != nil || !on {
		return false, err
	}
	step, ok := auth.CheckTOTP(secret, code, time.Now(), last)
	if !ok {
		return false, nil
	}
	return s.Store.UseTOTPStep(r.Context(), userID, step)
}

// ---- settings ----

// securityView is what the settings page shows beside the stored state.
type securityView struct {
	Setup struct {
		Token  string // proof that the password was given for this setup
		Secret string
		QR     template.URL
	}
	Codes []string // new recovery codes, shown this once
	Error string
}

func (s *Server) securityPage(w http.ResponseWriter, r *http.Request, u *store.User) {
	s.renderSecurity(w, r, u, securityView{})
}

func (s *Server) renderSecurity(w http.ResponseWriter, r *http.Request, u *store.User, v securityView) {
	if s.Cfg.LocalAuthDisabled {
		s.errorPage(w, r, http.StatusNotFound, "error.not_found")
		return
	}
	ctx := r.Context()
	_, on, _, err := s.Store.TOTP(ctx, u.ID)
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	left, err := s.Store.RecoveryCodesLeft(ctx, u.ID)
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	keys, err := s.Store.Passkeys(ctx, u.ID)
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	// the page can hold a secret or the recovery codes
	w.Header().Set("Cache-Control", "no-store")
	s.render(w, r, "security", map[string]any{"TOTP": on, "CodesLeft": left, "V": v,
		"Passkeys": keys, "CanPasskey": s.webAuthn() != nil})
}

func (s *Server) setupView(u *store.User, secret string) (v securityView, err error) {
	code, err := qr.Encode(auth.TOTPURL(secret, u.Name), qr.M)
	if err != nil {
		return v, fmt.Errorf("qr: %w", err)
	}
	v.Setup.Secret = secret
	v.Setup.QR = template.URL("data:image/png;base64," + base64.StdEncoding.EncodeToString(code.PNG()))
	return v, nil
}

// checkPassword checks the current password, sent as "current", of an account
// that has one. It returns "" when fine, else the message to show.
func (s *Server) checkPassword(r *http.Request, u *store.User) string {
	if !u.HasPassword {
		return ""
	}
	if !s.logins.Try(u.Name) {
		return "auth.too_many"
	}
	if _, err := s.Store.Login(r.Context(), u.Name, r.PostFormValue("current")); err != nil {
		return "auth.invalid_password"
	}
	s.logins.Succeed(u.Name)
	return ""
}

// confirmPassword asks for the password again before a change that would let
// whoever took over a session keep the account. It reports false after
// redirecting.
func (s *Server) confirmPassword(w http.ResponseWriter, r *http.Request, u *store.User) bool {
	key := s.checkPassword(r, u)
	if key == "" {
		return true
	}
	setFlash(w, key)
	http.Redirect(w, r, "/settings/security", http.StatusSeeOther)
	return false
}

func (s *Server) securityPost(w http.ResponseWriter, r *http.Request, u *store.User) {
	if s.Cfg.LocalAuthDisabled {
		s.errorPage(w, r, http.StatusForbidden, "error.forbidden")
		return
	}
	ctx := r.Context()
	secret, on, _, err := s.Store.TOTP(ctx, u.ID)
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	var v securityView
	switch action := r.PostFormValue("action"); {
	case action == "totp_start" && !on:
		// only password logins ask for the code
		if !u.HasPassword || !s.confirmPassword(w, r, u) {
			if !u.HasPassword {
				s.errorPage(w, r, http.StatusForbidden, "error.forbidden")
			}
			return
		}
		secret = auth.NewTOTPSecret()
		if err = s.Store.StartTOTP(ctx, u.ID, secret); err == nil {
			v, err = s.setupView(u, secret)
			v.Setup.Token = s.setups.put(u.ID)
		}
	case action == "totp_confirm" && !on && secret != "":
		// without the token, a taken-over session could see the secret again
		token := r.PostFormValue("setup")
		if id, ok := s.setups.get(token); !ok || id != u.ID {
			http.Redirect(w, r, "/settings/security", http.StatusSeeOther)
			return
		}
		step, ok := auth.CheckTOTP(secret, auth.NormalizeCode(r.PostFormValue("code")), time.Now(), 0)
		if !ok {
			if v, err = s.setupView(u, secret); err == nil {
				v.Error = "auth.code_invalid"
				v.Setup.Token = token
				w.WriteHeader(http.StatusBadRequest)
			}
			break
		}
		codes, hashes := auth.NewRecoveryCodes()
		s.setups.drop(token)
		if err = s.Store.ConfirmTOTP(ctx, u.ID, step, hashes); err == nil {
			v.Codes = codes
		}
	case action == "totp_codes" && on:
		if !s.confirmPassword(w, r, u) {
			return
		}
		codes, hashes := auth.NewRecoveryCodes()
		if err = s.Store.ReplaceRecoveryCodes(ctx, u.ID, hashes); err == nil {
			v.Codes = codes
		}
	case action == "totp_disable" && on:
		if !s.confirmPassword(w, r, u) {
			return
		}
		if err = s.Store.DisableTOTP(ctx, u.ID); err == nil {
			setFlash(w, "flash.saved")
			http.Redirect(w, r, "/settings/security", http.StatusSeeOther)
			return
		}
	default:
		http.Redirect(w, r, "/settings/security", http.StatusSeeOther)
		return
	}
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	s.renderSecurity(w, r, u, v)
}
