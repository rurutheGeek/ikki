package web

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"

	"github.com/go-webauthn/webauthn/protocol"
	"github.com/go-webauthn/webauthn/webauthn"

	"github.com/rurutheGeek/ikki/internal/i18n"
	"github.com/rurutheGeek/ikki/internal/store"
)

// Passkeys log in without a password. The browser and the device do the
// checking of the person (fingerprint, face, PIN), which is required, so no
// code from an app is asked afterwards.

const passkeyCookie = "ikki_passkey"

// ceremony is a registration or login the browser has not answered yet.
type ceremony struct {
	session webauthn.SessionData
	userID  string // who is adding a passkey; "" for a login
	name    string // what to call it
}

// webAuthn returns nil where passkeys cannot work: without password logins,
// and unless people reach ikki over https or on localhost under a host name.
func (s *Server) webAuthn() *webauthn.WebAuthn {
	if s.Cfg.LocalAuthDisabled {
		return nil
	}
	base, err := url.Parse(s.Cfg.BaseURL)
	if err != nil {
		return nil
	}
	host := base.Hostname()
	if host == "" || net.ParseIP(host) != nil || (base.Scheme != "https" && host != "localhost") {
		return nil
	}
	wa, err := webauthn.New(&webauthn.Config{
		RPID: strings.ToLower(host), RPDisplayName: "ikki",
		RPOrigins: []string{base.Scheme + "://" + strings.ToLower(base.Host)},
	})
	if err != nil {
		s.Log.Warn("passkeys are off", "err", err)
		return nil
	}
	return wa
}

type passkeyUser struct {
	u     *store.User
	creds []webauthn.Credential
}

func (p passkeyUser) WebAuthnID() []byte                         { return []byte(p.u.ID) }
func (p passkeyUser) WebAuthnName() string                       { return p.u.Name }
func (p passkeyUser) WebAuthnDisplayName() string                { return p.u.Name }
func (p passkeyUser) WebAuthnCredentials() []webauthn.Credential { return p.creds }

func (s *Server) passkeyUser(r *http.Request, u *store.User) (passkeyUser, error) {
	p := passkeyUser{u: u}
	keys, err := s.Store.Passkeys(r.Context(), u.ID)
	if err != nil {
		return p, err
	}
	for _, k := range keys {
		var c webauthn.Credential
		if err := json.Unmarshal(k.Data, &c); err != nil {
			return p, err
		}
		p.creds = append(p.creds, c)
	}
	return p, nil
}

func (s *Server) startCeremony(w http.ResponseWriter, c ceremony, options any) {
	http.SetCookie(w, &http.Cookie{Name: passkeyCookie, Value: s.ceremonies.put(c), Path: "/", HttpOnly: true,
		Secure: s.Cfg.SecureCookies, SameSite: http.SameSiteStrictMode, MaxAge: int(pendingTTL.Seconds())})
	writeJSON(w, 200, options)
}

// endCeremony returns the ceremony of this browser; each is answered once.
func (s *Server) endCeremony(w http.ResponseWriter, r *http.Request) (ceremony, bool) {
	c, err := r.Cookie(passkeyCookie)
	if err != nil {
		return ceremony{}, false
	}
	http.SetCookie(w, &http.Cookie{Name: passkeyCookie, Path: "/", MaxAge: -1})
	return s.ceremonies.take(c.Value)
}

// passkeyFail answers the page's script with a message to show.
func (s *Server) passkeyFail(w http.ResponseWriter, r *http.Request, code int, key string) {
	apiErr(w, code, i18n.T(s.newPage(w, r, nil).Lang, key))
}

const maxCredential = 64 << 10

// passkeyAdd begins adding a passkey to the signed-in account.
func (s *Server) passkeyAdd(w http.ResponseWriter, r *http.Request, u *store.User) {
	wa := s.webAuthn()
	if wa == nil {
		s.passkeyFail(w, r, http.StatusForbidden, "error.forbidden")
		return
	}
	name := strings.TrimSpace(r.PostFormValue("name"))
	if name == "" || tooLong(name, maxNameLen) {
		s.passkeyFail(w, r, http.StatusBadRequest, "error.bad_request")
		return
	}
	// a taken-over session must not get a way back in
	if key := s.checkPassword(r, u); key != "" {
		code := http.StatusUnauthorized
		if key == "auth.too_many" {
			code = http.StatusTooManyRequests
		}
		s.passkeyFail(w, r, code, key)
		return
	}
	user, err := s.passkeyUser(r, u)
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	options, session, err := wa.BeginRegistration(user,
		webauthn.WithAuthenticatorSelection(protocol.AuthenticatorSelection{
			ResidentKey: protocol.ResidentKeyRequirementRequired, RequireResidentKey: protocol.ResidentKeyRequired(),
			UserVerification: protocol.VerificationRequired}),
		webauthn.WithExclusions(webauthn.Credentials(user.creds).CredentialDescriptors()))
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	s.startCeremony(w, ceremony{session: *session, userID: u.ID, name: name}, options)
}

func (s *Server) passkeyAddFinish(w http.ResponseWriter, r *http.Request, u *store.User) {
	wa := s.webAuthn()
	c, ok := s.endCeremony(w, r)
	if wa == nil || !ok || c.userID != u.ID {
		s.passkeyFail(w, r, http.StatusBadRequest, "security.passkey_failed")
		return
	}
	user, err := s.passkeyUser(r, u)
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	var cred *webauthn.Credential
	parsed, err := protocol.ParseCredentialCreationResponseBody(io.LimitReader(r.Body, maxCredential))
	if err == nil {
		cred, err = wa.CreateCredential(user, c.session, parsed)
	}
	if err != nil {
		s.Log.Warn("passkey not added", "user", u.Name, "err", err)
		s.passkeyFail(w, r, http.StatusBadRequest, "security.passkey_failed")
		return
	}
	data, err := json.Marshal(cred)
	if err == nil {
		err = s.Store.AddPasskey(r.Context(), store.Passkey{ID: base64.RawURLEncoding.EncodeToString(cred.ID), UserID: u.ID, Name: c.name, Data: data})
	}
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	setFlash(w, "flash.saved")
	writeJSON(w, 200, map[string]any{"next": "/settings/security"})
}

func (s *Server) passkeyDelete(w http.ResponseWriter, r *http.Request, u *store.User) {
	if err := s.Store.DeletePasskey(r.Context(), u.ID, r.PostFormValue("id")); err != nil {
		s.serverError(w, r, err)
		return
	}
	setFlash(w, "flash.saved")
	http.Redirect(w, r, "/settings/security", http.StatusSeeOther)
}

// passkeyLogin begins a login: the device says who it is.
func (s *Server) passkeyLogin(w http.ResponseWriter, r *http.Request) {
	wa := s.webAuthn()
	if wa == nil {
		s.passkeyFail(w, r, http.StatusForbidden, "error.forbidden")
		return
	}
	options, session, err := wa.BeginDiscoverableLogin(webauthn.WithUserVerification(protocol.VerificationRequired))
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	s.startCeremony(w, ceremony{session: *session}, options)
}

var errNoPasskey = errors.New("unknown passkey")

func (s *Server) passkeyLoginFinish(w http.ResponseWriter, r *http.Request) {
	wa := s.webAuthn()
	c, ok := s.endCeremony(w, r)
	if wa == nil || !ok || c.userID != "" {
		s.passkeyFail(w, r, http.StatusBadRequest, "security.passkey_failed")
		return
	}
	var u *store.User
	find := func(_, handle []byte) (webauthn.User, error) {
		found, err := s.Store.User(r.Context(), string(handle))
		if err != nil || found.IsDisabled {
			return nil, errNoPasskey
		}
		u = found
		return s.passkeyUser(r, found)
	}
	var cred *webauthn.Credential
	// the next page comes in the query: the body is the device's answer
	next := r.URL.Query().Get("next")
	parsed, err := protocol.ParseCredentialRequestResponseBody(io.LimitReader(r.Body, maxCredential))
	if err == nil {
		_, cred, err = wa.ValidatePasskeyLogin(find, c.session, parsed)
	}
	if err == nil && cred.Authenticator.CloneWarning {
		err = errors.New("the passkey's counter went back")
	}
	if err != nil {
		s.Log.Warn("passkey login refused", "err", err)
		s.passkeyFail(w, r, http.StatusUnauthorized, "security.passkey_failed")
		return
	}
	data, err := json.Marshal(cred)
	if err == nil {
		err = s.Store.PasskeyUsed(r.Context(), base64.RawURLEncoding.EncodeToString(cred.ID), data)
	}
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	if err := s.newSession(w, r, u); err != nil {
		s.serverError(w, r, err)
		return
	}
	writeJSON(w, 200, map[string]any{"next": localPath(next, "/")})
}
