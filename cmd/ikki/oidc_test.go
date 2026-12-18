package main

import (
	"crypto/rand"
	"crypto/rsa"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	jose "github.com/go-jose/go-jose/v4"
	"github.com/go-jose/go-jose/v4/jwt"
)

// fakeIdP is a minimal OpenID provider: discovery, keys, token endpoint.
type fakeIdP struct {
	srv   *httptest.Server
	key   *rsa.PrivateKey
	mu    sync.Mutex
	codes map[string]map[string]any // code -> claims
}

func newIdP(t *testing.T) *fakeIdP {
	key, _ := rsa.GenerateKey(rand.Reader, 2048)
	p := &fakeIdP{key: key, codes: map[string]map[string]any{}}
	mux := http.NewServeMux()
	p.srv = httptest.NewServer(mux)
	t.Cleanup(p.srv.Close)
	iss := p.srv.URL
	mux.HandleFunc("/.well-known/openid-configuration", func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode(map[string]any{"issuer": iss, "authorization_endpoint": iss + "/authorize",
			"token_endpoint": iss + "/token", "jwks_uri": iss + "/keys", "id_token_signing_alg_values_supported": []string{"RS256"}})
	})
	mux.HandleFunc("/keys", func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode(jose.JSONWebKeySet{Keys: []jose.JSONWebKey{{Key: &key.PublicKey, KeyID: "k1", Algorithm: "RS256", Use: "sig"}}})
	})
	mux.HandleFunc("/token", func(w http.ResponseWriter, r *http.Request) {
		r.ParseForm()
		p.mu.Lock()
		claims, ok := p.codes[r.Form.Get("code")]
		delete(p.codes, r.Form.Get("code"))
		p.mu.Unlock()
		if !ok || r.Form.Get("code_verifier") == "" {
			w.WriteHeader(400)
			json.NewEncoder(w).Encode(map[string]string{"error": "invalid_grant"})
			return
		}
		sig, _ := jose.NewSigner(jose.SigningKey{Algorithm: jose.RS256, Key: key}, (&jose.SignerOptions{}).WithHeader("kid", "k1"))
		raw, _ := jwt.Signed(sig).Claims(claims).Serialize()
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]any{"access_token": "at", "token_type": "Bearer", "id_token": raw, "expires_in": 3600})
	})
	return p
}

// login runs the browser side: start, "log in" at the IdP as sub, come back.
// tamper may change the callback query or the claims.
func (p *fakeIdP) login(t *testing.T, c *client, sub, user string, tamper func(q url.Values, claims map[string]any)) resp {
	t.Helper()
	r := c.get("/auth/oidc?next=/collections")
	if r.Code != http.StatusFound || !strings.HasPrefix(r.Location, p.srv.URL+"/authorize") {
		t.Fatalf("start = %d %s", r.Code, r.Location)
	}
	auth, _ := url.Parse(r.Location)
	aq := auth.Query()
	if aq.Get("code_challenge") == "" || aq.Get("code_challenge_method") != "S256" {
		t.Fatal("no PKCE")
	}
	code := randomCode()
	claims := map[string]any{"iss": p.srv.URL, "sub": sub, "aud": "ikki", "exp": time.Now().Add(time.Hour).Unix(),
		"iat": time.Now().Unix(), "nonce": aq.Get("nonce"), "preferred_username": user}
	q := url.Values{"state": {aq.Get("state")}, "code": {code}}
	if tamper != nil {
		tamper(q, claims)
	}
	p.mu.Lock()
	p.codes[code] = claims
	p.mu.Unlock()
	return c.get("/auth/oidc/callback?" + q.Encode())
}

var codeN int

func randomCode() string { codeN++; return "code" + strings.Repeat("x", codeN) }

// AU-9
func TestOIDC(t *testing.T) {
	idp := newIdP(t)
	a := newApp(t, func(c *configT) {
		c.OIDC.Issuer, c.OIDC.ClientID, c.OIDC.ClientSecret, c.OIDC.AutoCreate = idp.srv.URL, "ikki", "secret", true
	})
	a.srv.Cfg.BaseURL = a.ts.URL
	c := a.client()
	r := idp.login(t, c, "sub-1", "kenji", nil)
	if r.Code != http.StatusSeeOther || r.Location != "/collections" {
		t.Fatalf("callback = %d %s", r.Code, r.Location)
	}
	u := c.me()
	if u == nil || u.Name != "kenji" || !u.IsAdmin() {
		t.Fatalf("user = %+v", u)
	}
	// the same person comes back to the same account, even with a new name
	c2 := a.client()
	idp.login(t, c2, "sub-1", "renamed", nil)
	if u2 := c2.me(); u2 == nil || u2.ID != u.ID {
		t.Fatal("same subject got another account")
	}
	// a clashing name gets a suffix; a very long name is cut
	c3 := a.client()
	idp.login(t, c3, "sub-2", "kenji", nil)
	if u3 := c3.me(); u3 == nil || u3.ID == u.ID || !strings.HasPrefix(u3.Name, "kenji-") || u3.IsAdmin() {
		t.Fatalf("second person = %+v", u3)
	}
	c4 := a.client()
	idp.login(t, c4, "sub-3", strings.Repeat("長", 100), nil)
	if u4 := c4.me(); u4 == nil || len([]rune(u4.Name)) > 64 {
		t.Fatalf("long name = %+v", u4)
	}

	for name, tamper := range map[string]func(url.Values, map[string]any){
		"wrong state":    func(q url.Values, _ map[string]any) { q.Set("state", "forged") },
		"no state":       func(q url.Values, _ map[string]any) { q.Del("state") },
		"wrong nonce":    func(_ url.Values, cl map[string]any) { cl["nonce"] = "other" },
		"wrong audience": func(_ url.Values, cl map[string]any) { cl["aud"] = "someone-else" },
		"expired":        func(_ url.Values, cl map[string]any) { cl["exp"] = time.Now().Add(-time.Hour).Unix() },
		"other issuer":   func(_ url.Values, cl map[string]any) { cl["iss"] = "https://evil.example" },
		"unknown code":   func(q url.Values, _ map[string]any) { q.Set("code", "nope") },
	} {
		c := a.client()
		r := idp.login(t, c, "sub-x-"+name, "mallory", tamper)
		if r.Code == http.StatusSeeOther || c.me() != nil {
			t.Errorf("%s: logged in (%d)", name, r.Code)
		}
	}

	// without auto-create, unknown people are refused but known ones log in
	b := newApp(t, func(c *configT) {
		c.OIDC.Issuer, c.OIDC.ClientID, c.OIDC.ClientSecret = idp.srv.URL, "ikki", "secret"
	})
	b.srv.Cfg.BaseURL = b.ts.URL
	if r := idp.login(t, b.client(), "sub-new", "x", nil); r.Code != http.StatusForbidden {
		t.Fatalf("auto-create off = %d", r.Code)
	}
	// a disabled account cannot log in through OIDC
	a.st.DB.Exec(`UPDATE user SET is_disabled = 1 WHERE id = ?`, u.ID)
	if r := idp.login(t, a.client(), "sub-1", "kenji", nil); r.Code != http.StatusForbidden {
		t.Fatalf("disabled = %d", r.Code)
	}
}
