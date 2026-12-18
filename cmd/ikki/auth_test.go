package main

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/rurutheGeek/ikki/internal/config"
)

// AU-1, AU-2, AU-10
func TestLoginAndAdmin(t *testing.T) {
	a := newApp(t)
	anon := a.client()
	if r := anon.get("/"); r.Code != http.StatusSeeOther || !strings.HasPrefix(r.Location, "/auth/login") {
		t.Fatalf("anonymous / = %d %s", r.Code, r.Location)
	}
	if r := anon.get("/api/v1/me"); r.Code != http.StatusUnauthorized {
		t.Fatalf("anonymous API = %d", r.Code)
	}
	admin := a.client().signup("alice")
	if !admin.IsAdmin() {
		t.Fatal("first user must be admin")
	}
	bob := a.client().signup("bob")
	if bob.IsAdmin() {
		t.Fatal("second user must not be admin")
	}

	c := a.client()
	wrongPw := c.login("alice", "nope-nope")
	noUser := c.login("nobody", "nope-nope")
	if wrongPw.Code != http.StatusUnauthorized || noUser.Code != http.StatusUnauthorized {
		t.Fatalf("bad logins = %d %d", wrongPw.Code, noUser.Code)
	}
	if strip(wrongPw.Body, "alice") != strip(noUser.Body, "nobody") {
		t.Fatal("wrong password and unknown name must look the same")
	}
	if r := c.login("alice", "password-alice"); r.Code != http.StatusSeeOther {
		t.Fatalf("login = %d", r.Code)
	}
	if r := c.get("/"); r.Code != 200 {
		t.Fatalf("after login / = %d", r.Code)
	}
}

func strip(body, name string) string { return strings.ReplaceAll(body, name, "") }

// AU-2 (limit): five wrong passwords lock the name, even with the right one.
func TestLoginLimit(t *testing.T) {
	a := newApp(t)
	a.client().signup("alice")
	c := a.client()
	for i := 0; i < 5; i++ {
		c.login("alice", "wrong-password")
	}
	if r := c.login("alice", "password-alice"); r.Code != http.StatusTooManyRequests {
		t.Fatalf("locked login = %d", r.Code)
	}
	if r := c.login("ALICE ", "password-alice"); r.Code != http.StatusTooManyRequests {
		t.Fatal("the lock must not depend on case or spaces")
	}
}

// AU-3, AU-4, AU-7
func TestSessionsEnd(t *testing.T) {
	a := newApp(t)
	admin := a.client()
	admin.signup("alice")
	phone, laptop := a.client(), a.client()
	bob := phone.signup("bob")
	laptop.login("bob", "password-bob")

	// AU-7: changing the password logs out the other device only
	if r := phone.post("/settings/password", "current", "password-bob", "password", "new-password", "password2", "new-password"); r.Code != http.StatusSeeOther {
		t.Fatalf("password change = %d", r.Code)
	}
	if phone.get("/").Code != 200 || laptop.get("/").Code != http.StatusSeeOther {
		t.Fatal("other sessions must end, this one must stay")
	}
	// AU-4: logout ends the session; an expired session does not work
	phone.post("/auth/logout")
	if phone.get("/").Code != http.StatusSeeOther {
		t.Fatal("logged out session still works")
	}
	laptop.login("bob", "new-password")
	a.st.DB.Exec(`UPDATE session SET expires_on = '2000-01-01T00:00:00.000Z' WHERE user_id = ?`, bob.ID)
	if laptop.get("/").Code != http.StatusSeeOther {
		t.Fatal("expired session still works")
	}
	// AU-3: disabling logs out and blocks login; admin reset logs out everywhere
	laptop.login("bob", "new-password")
	admin.post("/settings/users/"+bob.ID, "action", "disable")
	if laptop.get("/").Code != http.StatusSeeOther {
		t.Fatal("disabled user still logged in")
	}
	if r := laptop.login("bob", "new-password"); r.Code != http.StatusUnauthorized {
		t.Fatalf("disabled login = %d", r.Code)
	}
	admin.post("/settings/users/"+bob.ID, "action", "enable")
	laptop.login("bob", "new-password")
	admin.post("/settings/users/"+bob.ID, "action", "reset_password", "password", "reset-password")
	if laptop.get("/").Code != http.StatusSeeOther {
		t.Fatal("password reset must log the user out")
	}
}

// AU-5, AU-6
func TestSignupAndLocalAuthSwitches(t *testing.T) {
	a := newApp(t, func(c *config.Config) { c.DisableSignup = true })
	a.client().signup("alice") // the first account is always allowed
	if r := a.client().post("/auth/signup", "name", "eve", "password", "password-eve", "password2", "password-eve"); r.Code != http.StatusForbidden {
		t.Fatalf("closed sign-up = %d", r.Code)
	}
	b := newApp(t, func(c *config.Config) { c.LocalAuthDisabled = true })
	b.st.CreateUser(context.Background(), "alice", "password-alice", "", "en")
	if r := b.client().login("alice", "password-alice"); r.Code != http.StatusForbidden {
		t.Fatalf("password login with local auth off = %d", r.Code)
	}
}

// AU-6: with password login off, nobody may claim the empty server with a
// password; the first OIDC sign-in becomes the admin instead.
func TestNoPasswordSignupWhenLocalAuthIsOff(t *testing.T) {
	a := newApp(t, func(c *config.Config) { c.LocalAuthDisabled = true })
	c := a.client()
	if r := c.get("/auth/login"); r.Code != http.StatusOK || strings.Contains(r.Body, `name="password"`) {
		t.Fatalf("login page on an empty server = %d", r.Code)
	}
	if r := c.get("/auth/signup"); r.Code != http.StatusForbidden {
		t.Fatalf("sign-up page on an empty server = %d", r.Code)
	}
	if r := c.post("/auth/signup", "name", "eve", "password", "password-eve", "password2", "password-eve"); r.Code != http.StatusForbidden {
		t.Fatalf("sign-up on an empty server = %d", r.Code)
	}
	if n, _ := a.st.CountUsers(context.Background()); n != 0 {
		t.Fatalf("users = %d", n)
	}
}

// AU-8
func TestAPITokens(t *testing.T) {
	a := newApp(t)
	c := a.client()
	c.signup("alice")
	c.post("/settings/sharing", "action", "create_token", "name", "cli")
	page := c.get("/settings/sharing").Body
	tok := regexpFind(page, `ikki_[A-Za-z0-9_-]+`)
	if tok == "" {
		t.Fatal("token not shown once")
	}
	if strings.Contains(c.get("/settings/sharing").Body, tok) {
		t.Fatal("token shown a second time")
	}
	var stored int
	a.st.DB.QueryRow(`SELECT count(*) FROM api_token WHERE token_hash = ?`, tok).Scan(&stored)
	if stored != 0 {
		t.Fatal("token stored in plain text")
	}
	api := func() int {
		req, _ := http.NewRequest("GET", a.ts.URL+"/api/v1/me", nil)
		req.Header.Set("Authorization", "Bearer "+tok)
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		io.Copy(io.Discard, res.Body)
		res.Body.Close()
		return res.StatusCode
	}
	if api() != 200 {
		t.Fatal("token does not work")
	}
	var hash string
	a.st.DB.QueryRow(`SELECT token_hash FROM api_token`).Scan(&hash)
	c.post("/settings/sharing", "action", "delete_token", "id", hash)
	if api() != http.StatusUnauthorized {
		t.Fatal("deleted token still works")
	}
}
