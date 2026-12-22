package main

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"testing"

	"github.com/rurutheGeek/ikki/internal/config"
	"github.com/rurutheGeek/ikki/internal/media"
)

const goodKey = "good-key-0123456789"

// keyApp accepts only goodKey, instead of asking the real source.
func keyApp(t *testing.T, edit ...func(*config.Config)) (*app, *string) {
	a := newApp(t, edit...)
	tried := new(string)
	a.srv.Registry.Set(media.TMDB, nil) // the suite's fake one
	a.srv.TryProvider = func(_ context.Context, p media.Provider, _ media.Lot) error {
		if p.Source() == media.TMDB && *tried != goodKey {
			return errors.New("401 Unauthorized")
		}
		return nil
	}
	return a, tried
}

// SK-1, SK-2, SK-3: an administrator turns a source on and off without a restart.
func TestSourceKeys(t *testing.T) {
	a, tried := keyApp(t)
	admin, bob := a.client(), a.client()
	admin.signup("alice")
	bob.signup("bob")
	enabled := func() bool { _, ok := a.srv.Registry.Get(media.TMDB); return ok }
	imdb := func() bool { _, ok := a.srv.Imports.Lookup("imdb"); return ok }

	mustContain(t, admin.get("/media/movie/search").Body, `href="/settings/sources"`)
	mustNotContain(t, bob.get("/media/movie/search").Body, `href="/settings/sources"`)
	if r := bob.get("/settings/sources"); r.Code != http.StatusForbidden {
		t.Fatalf("page for a normal user = %d", r.Code)
	}
	if r := bob.post("/settings/sources", "service", "tmdb", "tmdb_access_token", goodKey); r.Code != http.StatusForbidden {
		t.Fatalf("save by a normal user = %d", r.Code)
	}

	*tried = "wrong"
	r := admin.post("/settings/sources", "service", "tmdb", "tmdb_access_token", "wrong-key")
	if r.Code != http.StatusBadRequest || enabled() {
		t.Fatalf("a bad key = %d, enabled %v", r.Code, enabled())
	}
	mustNotContain(t, r.Body, "wrong-key")

	*tried = goodKey
	admin.post("/settings/sources", "service", "tmdb", "tmdb_access_token", goodKey)
	if !enabled() || !imdb() {
		t.Fatalf("after saving: source %v, IMDb import %v", enabled(), imdb())
	}
	page := admin.get("/settings/sources").Body
	mustNotContain(t, page, goodKey)
	mustContain(t, page, `value="delete"`)
	mustContain(t, admin.get("/credits").Body, "not endorsed")
	mustContain(t, admin.get("/credits").Body, "/static/tmdb.svg")

	admin.post("/settings/sources", "service", "tmdb", "action", "delete")
	if enabled() || imdb() {
		t.Fatalf("after deleting: source %v, IMDb import %v", enabled(), imdb())
	}

	// a key that needs two values is not saved with one
	admin.post("/settings/sources", "service", "igdb", "igdb_client_id", "only-the-id")
	if _, ok := a.srv.Registry.Get(media.IGDB); ok {
		t.Fatal("half a key enabled IGDB")
	}

	al, b := newAPI(t, a, admin), newAPI(t, a, bob)
	b.must("GET", "/source-keys", nil, nil, 403)
	b.must("PUT", "/source-keys/tmdb", obj{"tmdb_access_token": goodKey}, nil, 403)
	b.must("DELETE", "/source-keys/tmdb", nil, nil, 403)
	*tried = "wrong"
	al.must("PUT", "/source-keys/tmdb", obj{"tmdb_access_token": "x"}, nil, 422)
	al.must("PUT", "/source-keys/tmdb", obj{}, nil, 400)
	al.must("PUT", "/source-keys/nope", obj{}, nil, 404)
	*tried = goodKey
	var out map[string]any
	al.must("PUT", "/source-keys/tmdb", obj{"tmdb_access_token": goodKey}, &out, 200)
	if !enabled() {
		t.Fatal("not enabled through the API")
	}
	al.must("GET", "/source-keys", nil, &out, 200)
	for _, v := range []string{goodKey, "only-the-id"} {
		j, _ := json.Marshal(out)
		if strings.Contains(string(j), v) {
			t.Fatalf("the API returns a key: %v", out)
		}
	}

	// the saved key is picked up at the next start
	a.srv.Registry.Set(media.TMDB, nil)
	a.srv.LoadKeys(context.Background())
	if !enabled() {
		t.Fatal("a saved key was not loaded")
	}
}

// SK-4: what the environment sets cannot be changed from the page.
func TestSourceKeyFromEnvironment(t *testing.T) {
	a, tried := keyApp(t, func(c *config.Config) { c.Providers.TMDBAccessToken = "from-env" })
	c := a.client()
	c.signup("alice")
	page := c.get("/settings/sources").Body
	mustNotContain(t, page, `name="tmdb_access_token"`)
	mustNotContain(t, page, "from-env")
	*tried = goodKey
	c.post("/settings/sources", "service", "tmdb", "tmdb_access_token", goodKey)
	if v, _ := a.st.Setting(context.Background(), "sourcekey.tmdb_access_token"); v != "" {
		t.Fatal("a key was saved over the environment's")
	}
	newAPI(t, a, c).must("DELETE", "/source-keys/tmdb", nil, nil, 409)
}
