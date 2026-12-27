package main

import (
	"bytes"
	"io"
	"mime/multipart"
	"net/http"
	"strings"
	"testing"
)

// SE-1, SE-2: cross-site form posts are refused; API tokens and webhooks are not.
func TestCrossSitePosts(t *testing.T) {
	a := newApp(t)
	c := a.client()
	c.signup("alice")
	mid := c.open("anime", "1")
	evil := a.client()
	evil.hc.Jar = c.hc.Jar // same browser, a form on another site
	evil.origin = "https://evil.example"
	if r := evil.post("/review", "entity_id", mid, "rating", "1", "text", "csrf"); r.Code != http.StatusForbidden {
		t.Fatalf("cross-site post = %d", r.Code)
	}
	evil.origin = "null"
	if r := evil.post("/auth/logout"); r.Code != http.StatusForbidden {
		t.Fatalf("null origin = %d", r.Code)
	}
	// a cookie with an Authorization header is not a login
	req, _ := http.NewRequest("POST", a.ts.URL+"/review", strings.NewReader("entity_id="+mid+"&text=x"))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Authorization", "Bearer nothing")
	if r := c.do(req); r.Code != http.StatusSeeOther || !strings.HasPrefix(r.Location, "/auth/login") {
		t.Fatalf("cookie + bad bearer = %d %s", r.Code, r.Location)
	}
	var n int
	a.st.DB.QueryRow(`SELECT count(*) FROM review`).Scan(&n)
	if n != 0 {
		t.Fatal("a cross-site request wrote a review")
	}
	// API with a token works without Origin
	tok := bearer(t, c)
	req, _ = http.NewRequest("POST", a.ts.URL+"/api/v1/reviews", strings.NewReader(`{"entity_id":"`+mid+`","rating":80,"text":"api"}`))
	req.Header.Set("Authorization", "Bearer "+tok)
	if r := c.do(req); r.Code != 200 {
		t.Fatalf("api post = %d %s", r.Code, r.Body)
	}
}

// SE-3, SE-6: what people type is shown as text.
func TestEscaping(t *testing.T) {
	a := newApp(t)
	c := a.client()
	c.signup("alice")
	mid := c.open("anime", "1")
	c.post("/review", "entity_id", mid, "text", "<script>alert(1)</script>\nline2", "visibility", "public")
	c.post("/collections", "name", `<img src=x onerror=alert(1)>`)
	page := c.get("/item/" + mid).Body
	mustNotContain(t, page, "<script>alert(1)")
	mustContain(t, page, "&lt;script&gt;alert(1)&lt;/script&gt;\nline2</textarea>") // the edit form
	for _, p := range []string{"/", "/activity"} {
		mustNotContain(t, c.get(p).Body, "<script>alert(1)")
		mustContain(t, c.get(p).Body, "&lt;script&gt;alert(1)&lt;/script&gt;\nline2</div>")
	}
	mustNotContain(t, c.get("/collections").Body, "<img src=x")
	// image and link URLs from a search result cannot run script
	r := c.get("/open?lot=anime&source=anilist&identifier=3&title=x&image=javascript:alert(1)")
	if r.Code != http.StatusSeeOther {
		t.Fatalf("open = %d", r.Code)
	}
	var img string
	a.st.DB.QueryRow(`SELECT coalesce(images,'') FROM metadata WHERE identifier = '3'`).Scan(&img)
	if strings.Contains(img, "javascript") {
		t.Fatal("javascript: image stored")
	}
	// R15: only sources this server has
	if r := c.get("/open?lot=anime&source=made_up&identifier=1"); r.Code != http.StatusBadRequest {
		t.Fatalf("unknown source = %d", r.Code)
	}
}

// SE-4: request bodies are bounded.
func TestBodyLimits(t *testing.T) {
	a := newApp(t)
	c := a.client()
	c.signup("alice")
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	mw.WriteField("source", "generic_json")
	fw, _ := mw.CreateFormFile("file", "big.json")
	fw.Write(bytes.Repeat([]byte(" "), 66<<20))
	mw.Close()
	req, _ := http.NewRequest("POST", a.ts.URL+"/settings/imports", &buf)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	req.Header.Set("Origin", a.ts.URL)
	if r := c.do(req); r.Code != http.StatusBadRequest {
		t.Fatalf("oversized import = %d", r.Code)
	}
	c.post("/settings/integrations", "action", "create", "provider", "generic_json_sink")
	var id string
	a.st.DB.QueryRow(`SELECT id FROM integration`).Scan(&id)
	res, err := http.Post(a.ts.URL+"/hooks/"+id, "application/json", io.MultiReader(strings.NewReader(`{"metadata":[`), strings.NewReader(strings.Repeat(" ", 9<<20)), strings.NewReader(`]}`)))
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode == 200 {
		t.Fatal("oversized webhook accepted")
	}
	// review text length
	mid := c.open("anime", "1")
	c.post("/review", "entity_id", mid, "text", strings.Repeat("あ", 10001))
	var n int
	a.st.DB.QueryRow(`SELECT count(*) FROM review`).Scan(&n)
	if n != 0 {
		t.Fatal("over-long review saved")
	}
}

// SE-5, R4, R8: cookies, redirects and headers.
func TestCookiesRedirectsHeaders(t *testing.T) {
	a := newApp(t, func(cfg *configT) { cfg.SecureCookies = true })
	c := a.client()
	c.post("/auth/signup", "name", "alice", "password", "password-alice", "password2", "password-alice")
	r := c.post("/auth/login", "name", "alice", "password", "password-alice", "next", "/\\evil.example")
	if r.Location != "/" {
		t.Fatalf("redirect to %q", r.Location)
	}
	for _, next := range []string{"//evil.example", "https://evil.example", "/ok\r\nX: y"} {
		r = c.post("/auth/login", "name", "alice", "password", "password-alice", "next", next)
		if r.Location != "/" {
			t.Fatalf("next %q redirected to %q", next, r.Location)
		}
	}
	r = c.post("/auth/login", "name", "alice", "password", "password-alice", "next", "/collections")
	if r.Location != "/collections" {
		t.Fatal("same-site next ignored")
	}
	var session string
	for _, h := range r.Header.Values("Set-Cookie") {
		if strings.HasPrefix(h, "ikki_session=") {
			session = h
		}
	}
	for _, flag := range []string{"HttpOnly", "Secure", "SameSite=Lax"} {
		if !strings.Contains(session, flag) {
			t.Errorf("session cookie lacks %s: %s", flag, session)
		}
	}
	h := c.get("/").Header
	if h.Get("X-Frame-Options") != "DENY" || h.Get("X-Content-Type-Options") != "nosniff" || h.Get("Referrer-Policy") != "same-origin" {
		t.Fatalf("headers = %v", h)
	}
}
