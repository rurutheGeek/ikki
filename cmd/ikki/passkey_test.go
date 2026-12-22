package main

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/fxamacker/cbor/v2"

	"github.com/rurutheGeek/ikki/internal/config"
)

// authenticator stands in for a phone or security key.
type authenticator struct {
	t      *testing.T
	origin string
	id     []byte
	key    *ecdsa.PrivateKey
	handle []byte
	count  uint32
	flags  byte // user present 0x01, user verified 0x04
}

var b64 = base64.RawURLEncoding.EncodeToString

func newAuthenticator(t *testing.T) *authenticator {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	id := make([]byte, 32)
	rand.Read(id)
	return &authenticator{t: t, origin: "https://ikki.test", id: id, key: key, flags: 0x05}
}

func (a *authenticator) data(attested []byte) []byte {
	rp := sha256.Sum256([]byte("ikki.test"))
	flags := a.flags
	if attested != nil {
		flags |= 0x40
	}
	out := append(rp[:], flags)
	out = binary.BigEndian.AppendUint32(out, a.count)
	return append(out, attested...)
}

func (a *authenticator) clientData(kind, challenge string) []byte {
	b, _ := json.Marshal(map[string]any{"type": kind, "challenge": challenge, "origin": a.origin})
	return b
}

type ceremonyOptions struct {
	PublicKey struct {
		Challenge string `json:"challenge"`
		User      struct {
			ID string `json:"id"`
		} `json:"user"`
	} `json:"publicKey"`
}

// create answers registration options.
func (a *authenticator) create(options string) string {
	var o ceremonyOptions
	if err := json.Unmarshal([]byte(options), &o); err != nil || o.PublicKey.Challenge == "" {
		a.t.Fatalf("options: %s", options)
	}
	a.handle, _ = base64.RawURLEncoding.DecodeString(o.PublicKey.User.ID)
	pub, err := a.key.PublicKey.Bytes() // 0x04 | x | y
	if err != nil {
		a.t.Fatal(err)
	}
	cose, _ := cbor.Marshal(map[int]any{1: 2, 3: -7, -1: 1, -2: pub[1:33], -3: pub[33:]})
	att := make([]byte, 16) // no model identifier
	att = binary.BigEndian.AppendUint16(att, uint16(len(a.id)))
	att = append(append(att, a.id...), cose...)
	obj, _ := cbor.Marshal(map[string]any{"fmt": "none", "attStmt": map[string]any{}, "authData": a.data(att)})
	b, _ := json.Marshal(map[string]any{"id": b64(a.id), "rawId": b64(a.id), "type": "public-key",
		"response": map[string]any{"clientDataJSON": b64(a.clientData("webauthn.create", o.PublicKey.Challenge)), "attestationObject": b64(obj)}})
	return string(b)
}

// get answers login options.
func (a *authenticator) get(options string) string {
	var o ceremonyOptions
	if err := json.Unmarshal([]byte(options), &o); err != nil || o.PublicKey.Challenge == "" {
		a.t.Fatalf("options: %s", options)
	}
	a.count++
	client := a.clientData("webauthn.get", o.PublicKey.Challenge)
	data := a.data(nil)
	hash := sha256.Sum256(client)
	digest := sha256.Sum256(append(append([]byte{}, data...), hash[:]...))
	sig, err := ecdsa.SignASN1(rand.Reader, a.key, digest[:])
	if err != nil {
		a.t.Fatal(err)
	}
	b, _ := json.Marshal(map[string]any{"id": b64(a.id), "rawId": b64(a.id), "type": "public-key",
		"response": map[string]any{"clientDataJSON": b64(client), "authenticatorData": b64(data), "signature": b64(sig), "userHandle": b64(a.handle)}})
	return string(b)
}

func (c *client) postJSON(path, body string) resp {
	req, _ := http.NewRequest("POST", c.a.ts.URL+path, io.NopCloser(strings.NewReader(body)))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Origin", c.origin)
	return c.do(req)
}

func httpsApp(t *testing.T) *app {
	return newApp(t, func(c *config.Config) { c.BaseURL = "https://ikki.test" })
}

func addPasskey(t *testing.T, c *client, password string, a *authenticator) {
	t.Helper()
	r := c.post("/settings/security/passkeys", "name", "phone", "current", password)
	if r.Code != http.StatusOK {
		t.Fatalf("begin = %d %s", r.Code, r.Body)
	}
	if r := c.postJSON("/settings/security/passkeys/finish", a.create(r.Body)); r.Code != http.StatusOK {
		t.Fatalf("finish = %d %s", r.Code, r.Body)
	}
}

// tryPasskey logs a new browser in and reports whether it worked.
func tryPasskey(t *testing.T, app *app, a *authenticator) bool {
	t.Helper()
	c := app.client()
	r := c.post("/auth/passkey")
	if r.Code != http.StatusOK {
		t.Fatalf("begin = %d %s", r.Code, r.Body)
	}
	c.postJSON("/auth/passkey/finish", a.get(r.Body))
	return c.loggedIn()
}

// PK-1..PK-4: a passkey logs in without a password, and only the right answer does.
func TestPasskeys(t *testing.T) {
	app := httpsApp(t)
	alice := app.client()
	alice.signup("alice")
	mustNotContain(t, app.client().get("/auth/login").Body, "data-passkey-login") // nobody has one yet

	if r := alice.post("/settings/security/passkeys", "name", "phone", "current", "nope-nope"); r.Code != http.StatusUnauthorized {
		t.Fatalf("a wrong password = %d", r.Code)
	}
	dev := newAuthenticator(t)
	addPasskey(t, alice, "password-alice", dev)
	mustContain(t, alice.get("/settings/security").Body, "phone")
	mustContain(t, app.client().get("/auth/login").Body, "data-passkey-login")

	c := app.client()
	r := c.post("/auth/passkey")
	answer := dev.get(r.Body)
	r = c.postJSON("/auth/passkey/finish?next=//elsewhere.example", answer)
	if r.Code != http.StatusOK || !strings.Contains(r.Body, `"next":"/"`) {
		t.Fatalf("login = %d %s", r.Code, r.Body)
	}
	if !c.loggedIn() {
		t.Fatal("the passkey did not log in")
	}

	// the same answer again, to the same or another challenge
	d := app.client()
	if r := d.postJSON("/auth/passkey/finish", answer); r.Code == http.StatusOK {
		t.Fatal("an answer worked without a challenge")
	}
	d.post("/auth/passkey")
	d.postJSON("/auth/passkey/finish", answer)
	if d.loggedIn() {
		t.Fatal("an old answer was accepted")
	}

	// another site, a person who was not checked, and a counter going back
	for name, spoil := range map[string]func(x *authenticator){
		"origin":     func(x *authenticator) { x.origin = "https://elsewhere.example" },
		"unverified": func(x *authenticator) { x.flags = 0x01 },
		"counter":    func(x *authenticator) { x.count = 0 },
		"unknown":    func(x *authenticator) { x.id = []byte("another credential id") },
	} {
		x := *dev
		spoil(&x)
		if tryPasskey(t, app, &x) {
			t.Errorf("%s: logged in", name)
		}
	}
	if !tryPasskey(t, app, dev) {
		t.Fatal("the good device stopped working")
	}

	// disabled accounts stay out
	u, _ := app.st.UserByName(context.Background(), "alice")
	app.st.SetUserDisabled(context.Background(), u.ID, true)
	if tryPasskey(t, app, dev) {
		t.Fatal("a disabled user logged in")
	}
	app.st.SetUserDisabled(context.Background(), u.ID, false)

	// removing it
	e := app.client()
	e.post("/auth/login", "name", "alice", "password", "password-alice")
	keys, _ := app.st.Passkeys(context.Background(), u.ID)
	bob := app.client()
	bob.signup("bob")
	bob.post("/settings/security/passkeys/delete", "id", keys[0].ID)
	if !tryPasskey(t, app, dev) {
		t.Fatal("someone else removed the passkey")
	}
	e.post("/settings/security/passkeys/delete", "id", keys[0].ID)
	if tryPasskey(t, app, dev) {
		t.Fatal("a removed passkey logged in")
	}
}

// PK-7: a passkey synced between devices says so in its flags, and keeps working.
func TestSyncedPasskey(t *testing.T) {
	app := httpsApp(t)
	alice := app.client()
	alice.signup("alice")
	dev := newAuthenticator(t)
	dev.flags = 0x1d // present, verified, may be backed up, is backed up
	addPasskey(t, alice, "password-alice", dev)
	if !tryPasskey(t, app, dev) || !tryPasskey(t, app, dev) {
		t.Fatal("a synced passkey did not log in")
	}
}

// PK-5: a registration cannot be finished by another account.
func TestPasskeyRegistrationBelongsToItsUser(t *testing.T) {
	app := httpsApp(t)
	alice, bob := app.client(), app.client()
	alice.signup("alice")
	bob.signup("bob")
	r := alice.post("/settings/security/passkeys", "name", "phone", "current", "password-alice")
	dev := newAuthenticator(t)
	answer := dev.create(r.Body)
	if r := bob.postJSON("/settings/security/passkeys/finish", answer); r.Code == http.StatusOK {
		t.Fatal("bob finished alice's registration")
	}
}

// PK-6: without https or with only OpenID Connect there are no passkeys.
func TestNoPasskeys(t *testing.T) {
	for name, edit := range map[string]func(*config.Config){
		"http":      func(c *config.Config) { c.BaseURL = "http://ikki.test" },
		"address":   func(c *config.Config) { c.BaseURL = "https://192.0.2.1" },
		"oidc only": func(c *config.Config) { c.BaseURL = "https://ikki.test"; c.LocalAuthDisabled = true },
	} {
		app := newApp(t, edit)
		if r := app.client().post("/auth/passkey"); r.Code != http.StatusForbidden {
			t.Errorf("%s: begin = %d", name, r.Code)
		}
	}
}
