package main

import (
	"context"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/rurutheGeek/ikki/internal/auth"
	"github.com/rurutheGeek/ikki/internal/config"
)

// code returns what the app would show, for a step that was not used yet.
func code(t *testing.T, secret string, offset int) string {
	t.Helper()
	c, err := auth.TOTPAt(secret, time.Now().Add(time.Duration(offset)*30*time.Second))
	if err != nil {
		t.Fatal(err)
	}
	return c
}

// enableTOTP turns the app on for a signed-in user and returns the secret and
// the recovery codes.
func enableTOTP(t *testing.T, a *app, c *client, name, password string) (string, []string) {
	t.Helper()
	start := c.post("/settings/security", "action", "totp_start", "current", password).Body
	mustContain(t, start, `class="qr"`)
	_, setup, _ := strings.Cut(start, `name="setup" value="`)
	setup, _, _ = strings.Cut(setup, `"`)
	u, err := a.st.UserByName(context.Background(), name)
	if err != nil {
		t.Fatal(err)
	}
	secret, _, _, err := a.st.TOTP(context.Background(), u.ID)
	if err != nil || secret == "" {
		t.Fatalf("no secret: %v", err)
	}
	page := c.post("/settings/security", "action", "totp_confirm", "setup", setup, "code", code(t, secret, -1)).Body
	_, list, ok := strings.Cut(page, `<pre class="codes">`)
	if !ok {
		t.Fatalf("no recovery codes shown: %s", page)
	}
	list, _, _ = strings.Cut(list, "</pre>")
	return secret, strings.Fields(list)
}

func (c *client) loggedIn() bool { return c.get("/settings").Code == http.StatusOK }

// SF-1..SF-4: the authenticator app and recovery codes.
func TestTOTPLogin(t *testing.T) {
	a := newApp(t)
	alice := a.client()
	alice.signup("alice")
	const pw = "password-alice"

	// a wrong password does not start the setup
	alice.post("/settings/security", "action", "totp_start", "current", "nope-nope")
	mustNotContain(t, alice.get("/settings/security").Body, `class="qr"`)
	secret, recovery := enableTOTP(t, a, alice, "alice", pw)
	if len(recovery) != 10 {
		t.Fatalf("recovery codes = %v", recovery)
	}
	page := alice.get("/settings/security").Body
	mustNotContain(t, page, secret)
	mustNotContain(t, page, recovery[0])

	login := func() *client {
		c := a.client()
		r := c.post("/auth/login", "name", "alice", "password", pw)
		if r.Code != http.StatusSeeOther && r.Code != http.StatusOK {
			t.Fatalf("login = %d", r.Code)
		}
		if c.loggedIn() {
			t.Fatal("the password alone logged in")
		}
		return c
	}
	c := login()
	if r := c.post("/auth/code", "code", "000000x"); r.Code != http.StatusUnauthorized {
		t.Fatalf("a wrong code = %d", r.Code)
	}
	good := code(t, secret, 0)
	c.post("/auth/code", "code", good)
	if !c.loggedIn() {
		t.Fatal("the right code did not log in")
	}

	// the same code does not work again
	d := login()
	d.post("/auth/code", "code", good)
	if d.loggedIn() {
		t.Fatal("a code worked twice")
	}

	// a recovery code works once, typed in any case
	d.post("/auth/code", "code", " "+strings.ToUpper(recovery[0])+" ")
	if !d.loggedIn() {
		t.Fatal("a recovery code did not log in")
	}
	e := login()
	e.post("/auth/code", "code", recovery[0])
	if e.loggedIn() {
		t.Fatal("a recovery code worked twice")
	}

	// five wrong codes end the attempt: the password is asked again
	f := login()
	for range 5 {
		f.post("/auth/code", "code", "abc")
	}
	f.post("/auth/code", "code", recovery[1])
	if f.loggedIn() {
		t.Fatal("the attempt survived five wrong codes")
	}

	// ten wrong app codes lock them, even across new logins; recovery codes still work
	stale := code(t, secret, -20)
	for range 2 {
		x := login()
		for range 5 {
			x.post("/auth/code", "code", stale)
		}
	}
	g := login()
	if r := g.post("/auth/code", "code", code(t, secret, 1)); r.Code != http.StatusTooManyRequests {
		t.Fatalf("after ten failures = %d", r.Code)
	}
	g.post("/auth/code", "code", recovery[1])
	if !g.loggedIn() {
		t.Fatal("recovery code refused while app codes are locked")
	}

	// without the password step there is nothing to answer
	h := a.client()
	h.post("/auth/code", "code", recovery[2])
	if h.loggedIn() {
		t.Fatal("logged in without a password")
	}

	// turning it off needs the password
	alice.post("/settings/security", "action", "totp_disable", "current", "nope-nope")
	login()
	alice.post("/settings/security", "action", "totp_disable", "current", pw)
	i := a.client()
	i.post("/auth/login", "name", "alice", "password", pw)
	if !i.loggedIn() {
		t.Fatal("still asked for a code after turning it off")
	}
}

// SF-5: an administrator can help someone who lost the app.
func TestResetProtection(t *testing.T) {
	a := newApp(t)
	admin, bob := a.client(), a.client()
	admin.signup("alice")
	bob.signup("bob")
	enableTOTP(t, a, bob, "bob", "password-bob")
	u, _ := a.st.UserByName(context.Background(), "bob")
	mustContain(t, admin.get("/settings/users").Body, `value="reset_protection"`)
	bob.post("/settings/users/"+u.ID, "action", "reset_protection") // not an administrator
	if _, on, _, _ := a.st.TOTP(context.Background(), u.ID); !on {
		t.Fatal("a user removed it through the admin page")
	}
	admin.post("/settings/users/"+u.ID, "action", "reset_protection")
	if _, on, _, _ := a.st.TOTP(context.Background(), u.ID); on {
		t.Fatal("not removed")
	}
	mustNotContain(t, admin.get("/settings/users").Body, `value="reset_protection"`)
}

// SF-7: an API token cannot change how one logs in, and the secret being set up
// is shown again only to whoever gave the password.
func TestSecurityNeedsTheSessionAndThePassword(t *testing.T) {
	a := newApp(t)
	c := a.client()
	c.signup("alice")
	token := bearer(t, c)
	for _, path := range []string{"/settings/security", "/settings/security/passkeys/delete"} {
		req, _ := http.NewRequest("POST", a.ts.URL+path, strings.NewReader("action=totp_start&current=password-alice"))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		req.Header.Set("Authorization", "Bearer "+token)
		if r := a.client().do(req); r.Code != http.StatusForbidden {
			t.Fatalf("%s with a token = %d", path, r.Code)
		}
	}
	c.post("/settings/security", "action", "totp_start", "current", "password-alice")
	r := c.post("/settings/security", "action", "totp_confirm", "code", "000000x")
	mustNotContain(t, r.Body, `class="qr"`)
	mustNotContain(t, c.get("/settings/security").Body, `class="qr"`)
}

// SF-6: where only OpenID Connect logs in, none of this exists.
func TestNoSecondStepWithoutPasswordLogin(t *testing.T) {
	a := newApp(t)
	c := a.client()
	c.signup("alice")
	a.srv.Cfg = func(cfg config.Config) config.Config { cfg.LocalAuthDisabled = true; return cfg }(a.srv.Cfg)
	mustNotContain(t, c.get("/settings").Body, "/settings/security")
	if r := c.get("/settings/security"); r.Code != http.StatusNotFound {
		t.Fatalf("security page = %d", r.Code)
	}
	if r := c.post("/settings/security", "action", "totp_start", "current", "password-alice"); r.Code != http.StatusForbidden {
		t.Fatalf("setup = %d", r.Code)
	}
	if r := a.client().get("/auth/code"); r.Code == http.StatusOK && strings.Contains(r.Body, `name="code"`) {
		t.Fatal("code page without a login")
	}
}
