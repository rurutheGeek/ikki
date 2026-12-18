package web

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/coreos/go-oidc/v3/oidc"
	"golang.org/x/oauth2"

	"github.com/rurutheGeek/ikki/internal/store"
)

// oidcClient is created on first use, so a server without OIDC never contacts an issuer.
type oidcClient struct {
	once     sync.Once
	err      error
	provider *oidc.Provider
	verifier *oidc.IDTokenVerifier
	config   oauth2.Config
}

func (s *Server) oidc(ctx context.Context) (*oidcClient, error) {
	c := s.oidcState
	c.once.Do(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		p, err := oidc.NewProvider(ctx, s.Cfg.OIDC.Issuer)
		if err != nil {
			c.err = err
			return
		}
		c.provider = p
		c.verifier = p.Verifier(&oidc.Config{ClientID: s.Cfg.OIDC.ClientID})
		c.config = oauth2.Config{ClientID: s.Cfg.OIDC.ClientID, ClientSecret: s.Cfg.OIDC.ClientSecret, Endpoint: p.Endpoint(),
			RedirectURL: s.Cfg.BaseURL + "/auth/oidc/callback", Scopes: []string{oidc.ScopeOpenID, "profile", "email"}}
	})
	if c.err != nil {
		// allow a retry later
		s.oidcState = &oidcClient{}
	}
	return c, c.err
}

func randString() string {
	b := make([]byte, 24)
	rand.Read(b)
	return base64.RawURLEncoding.EncodeToString(b)
}

func (s *Server) oidcStart(w http.ResponseWriter, r *http.Request) {
	if !s.Cfg.OIDCEnabled() {
		s.errorPage(w, r, http.StatusNotFound, "error.not_found")
		return
	}
	c, err := s.oidc(r.Context())
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	state, nonce, verifier := randString(), randString(), oauth2.GenerateVerifier()
	next := r.FormValue("next")
	if !strings.HasPrefix(next, "/") || strings.HasPrefix(next, "//") {
		next = "/"
	}
	for k, v := range map[string]string{"ikki_oidc_state": state, "ikki_oidc_nonce": nonce, "ikki_oidc_verifier": verifier, "ikki_oidc_next": next} {
		http.SetCookie(w, &http.Cookie{Name: k, Value: v, Path: "/auth/oidc", MaxAge: 600, HttpOnly: true, Secure: s.Cfg.SecureCookies, SameSite: http.SameSiteLaxMode})
	}
	http.Redirect(w, r, c.config.AuthCodeURL(state, oidc.Nonce(nonce), oauth2.S256ChallengeOption(verifier)), http.StatusFound)
}

func cookieVal(r *http.Request, name string) string {
	c, err := r.Cookie(name)
	if err != nil {
		return ""
	}
	return c.Value
}

func (s *Server) oidcCallback(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	c, err := s.oidc(ctx)
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	if r.FormValue("state") == "" || r.FormValue("state") != cookieVal(r, "ikki_oidc_state") {
		s.errorPage(w, r, http.StatusBadRequest, "error.bad_request")
		return
	}
	tok, err := c.config.Exchange(ctx, r.FormValue("code"), oauth2.VerifierOption(cookieVal(r, "ikki_oidc_verifier")))
	if err != nil {
		s.Log.Warn("oidc exchange failed", "err", err)
		s.errorPage(w, r, http.StatusUnauthorized, "auth.invalid")
		return
	}
	raw, _ := tok.Extra("id_token").(string)
	idt, err := c.verifier.Verify(ctx, raw)
	if err != nil || idt.Nonce != cookieVal(r, "ikki_oidc_nonce") {
		s.errorPage(w, r, http.StatusUnauthorized, "auth.invalid")
		return
	}
	var claims struct {
		PreferredUsername string `json:"preferred_username"`
		Name              string `json:"name"`
		Email             string `json:"email"`
	}
	idt.Claims(&claims)
	sub := idt.Issuer + "|" + idt.Subject
	u, err := s.Store.UserByOIDC(ctx, sub)
	if err != nil {
		if !s.Cfg.OIDC.AutoCreate {
			s.errorPage(w, r, http.StatusForbidden, "auth.signup_disabled")
			return
		}
		name := firstNonEmpty(claims.PreferredUsername, claims.Name, strings.Split(claims.Email, "@")[0], "user")
		if r := []rune(strings.TrimSpace(name)); len(r) > maxNameLen-5 {
			name = string(r[:maxNameLen-5]) // room for the "-abcd" added on a clash
		}
		for i := 0; i < 20; i++ {
			try := name
			if i > 0 {
				try = name + "-" + randString()[:4]
			}
			u, err = s.Store.CreateUser(ctx, try, "", sub, s.lang(r))
			if !errors.Is(err, store.ErrNameTaken) {
				break
			}
		}
		if err != nil {
			s.serverError(w, r, err)
			return
		}
	}
	if u.IsDisabled {
		s.errorPage(w, r, http.StatusForbidden, "error.forbidden")
		return
	}
	for _, k := range []string{"ikki_oidc_state", "ikki_oidc_nonce", "ikki_oidc_verifier"} {
		http.SetCookie(w, &http.Cookie{Name: k, Value: "", Path: "/auth/oidc", MaxAge: -1})
	}
	r.Form.Set("next", cookieVal(r, "ikki_oidc_next"))
	s.startSession(w, r, u)
}

func firstNonEmpty(v ...string) string {
	for _, s := range v {
		if strings.TrimSpace(s) != "" {
			return strings.TrimSpace(s)
		}
	}
	return ""
}
