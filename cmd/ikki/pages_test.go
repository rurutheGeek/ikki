package main

import (
	"context"
	"net/http"
	"regexp"
	"runtime/pprof"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/rurutheGeek/ikki/internal/i18n"
	"github.com/rurutheGeek/ikki/internal/media"
)

// UI-1, UI-2: every page opens, with data, in both languages, and no page
// asks for a text the dictionaries do not have.
func TestAllPages(t *testing.T) {
	var mu sync.Mutex
	missing := map[string]bool{}
	i18n.OnMissing = func(k string) { mu.Lock(); missing[k] = true; mu.Unlock() }
	defer func() { i18n.OnMissing = nil }()

	a, _ := pluginApp(t)
	c := a.client()
	u := c.signup("alice")
	c.upload(zipOf(t, zipped{name: "plugin.json", body: notesJSON}, zipped{name: "main.js", body: "export default () => {}"}))
	c.upload(zipOf(t, zipped{name: "plugin.json", body: placesJSON}))
	t.Cleanup(func() { media.SetKinds(nil) })
	bob := a.client()
	bob.signup("bob")
	f := c.open("anime", "1")
	m := c.open("manga", "m2")
	s := c.open("show", "s1")
	mv := c.open("movie", "f1")
	p := c.open("podcast", "p1")
	c.post("/item/"+f+"/seen", "state", "completed")
	c.post("/item/"+s+"/seen", "state", "in_progress", "season", "1", "episode", "2")
	c.post("/item/"+m+"/seen", "state", "in_progress", "chapter", "3")
	c.post("/review", "entity_id", f, "rating", "4", "text", "good")
	bob.post("/review", "entity_id", f, "rating", "2", "text", "meh")
	c.post("/collections", "name", "Mine")
	var col, genre string
	a.st.DB.QueryRow(`SELECT id FROM collection WHERE name = 'Mine'`).Scan(&col)
	c.post("/collections/"+col+"/add", "entity_id", f)
	a.st.DB.QueryRow(`SELECT id FROM genre LIMIT 1`).Scan(&genre)
	a.st.DB.Exec(`INSERT INTO person(id, source, identifier, name) VALUES ('per_1', 'anilist', '99', 'Someone')`)
	a.st.DB.Exec(`INSERT INTO metadata_group(id, lot, source, identifier, title) VALUES ('grp_1', 'anime', 'anilist', '77', 'A series')`)
	c.post("/settings/sharing", "action", "create_link", "name", "l")
	share := regexpFind(c.get("/settings/sharing").Body, `/share/[A-Za-z0-9_-]+`)
	a.turnOn("jellyfin")
	c.post("/settings/integrations", "action", "create", "provider", "jellyfin_sink")
	a.turnOn("ntfy")
	c.post("/settings/notifications", "action", "add", "lot", "ntfy", "ntfy_topic", "x")
	c.post("/media/anime/create", "title", "Hand made")
	_ = u
	c.post("/settings/plugins", "plugin", "notes", "plugin", "places", "plugin", "genres", "plugin", "calendar", "plugin", "statistics", "plugin", "compare")

	place := c.place(t)
	c.post("/item/"+place+"/seen", "field_orders", "rows", "field_orders.item", "Special", "field_orders.price", "900")

	pages := []string{"/item/" + place, "/item/" + place + "/edit", "/item/" + place + "/quick", "/settings/plugins/places", "/", "/activity", "/compare", "/calendar", "/statistics", "/collections", "/collections/" + col,
		"/genres", "/genres/" + genre, "/group/grp_1", "/person/per_1",
		"/item/" + f, "/item/" + m, "/item/" + s, "/item/" + mv, "/item/" + p,
		"/settings", "/settings/imports", "/settings/sharing", "/settings/integrations", "/settings/notifications", "/settings/users", "/settings/plugins", "/settings/plugins/notes", "/p/notes/all",
		share, "/manifest.webmanifest", "/sw.js", "/healthz"}
	for _, l := range media.AllLots() {
		pages = append(pages, "/media/"+string(l), "/media/"+string(l)+"/search?q=e", "/media/"+string(l)+"/create")
	}
	for _, lang := range []string{"en", "ja"} {
		c.post("/auth/language", "lang", lang)
		for _, path := range pages {
			r := c.get(path)
			if r.Code != 200 {
				t.Errorf("%s %s = %d", lang, path, r.Code)
			}
		}
	}
	anon := a.client()
	for _, path := range []string{"/auth/login", "/auth/signup", "/item/nope", "/nope"} {
		anon.get(path)
	}
	if r := c.get("/item/met_nope"); r.Code != http.StatusNotFound {
		t.Errorf("missing work = %d", r.Code)
	}
	if len(missing) > 0 {
		t.Errorf("texts missing from the dictionaries: %v", missing)
	}
}

// PV-3: a source that fails or is slow shows an error page, not a broken one.
func TestSourceFailures(t *testing.T) {
	a := newApp(t)
	c := a.client()
	c.signup("alice")
	for _, id := range []string{"err500", "slow"} {
		failingWorks.Store(id, true)
	}
	mid := c.open("anime", "1")
	a.st.DB.Exec(`UPDATE metadata SET identifier = 'err500', last_updated_on = '2000-01-01T00:00:00.000Z' WHERE id = ?`, mid)
	if r := c.get("/item/" + mid); r.Code != 200 {
		t.Fatalf("stale work with failing source = %d", r.Code) // old details are shown
	}
	if r := c.post("/item/" + mid + "/refresh"); r.Code != http.StatusSeeOther {
		t.Fatalf("refresh with failing source = %d", r.Code)
	}
	if r := c.get("/media/anime/search?q=fail"); r.Code != 200 || !strings.Contains(r.Body, `<div class="error">`) {
		t.Fatalf("failed search = %d", r.Code)
	}
}

// NF-2: with no notifications, fetching integrations or imports, nothing
// runs in the background.
func TestNoIdleGoroutines(t *testing.T) {
	// loops of earlier tests may still be waiting for their next tick: count
	// what this app adds
	count := func(name string) int {
		var b strings.Builder
		pprof.Lookup("goroutine").WriteTo(&b, 2)
		return strings.Count(b.String(), name)
	}
	names := []string{"notify.(*Service).loop", "integrations.(*Service).yankLoop", "transfer.(*Jobs).Start", "translate.(*Service).loop", "transfer.(*Jobs).Keep"}
	before := map[string]int{}
	for _, n := range names {
		before[n] = count(n)
	}
	a := newApp(t)
	c := a.client()
	c.signup("alice")
	c.open("anime", "1")
	a.turnOn("jellyfin")
	c.post("/settings/integrations", "action", "create", "provider", "jellyfin_sink") // webhook only
	time.Sleep(50 * time.Millisecond)
	for _, n := range names {
		if count(n) > before[n] {
			t.Errorf("%s runs while unused", n)
		}
	}
	// and it does start once used
	a.turnOn("ntfy")
	c.post("/settings/notifications", "action", "add", "lot", "ntfy", "ntfy_topic", "x")
	if !a.srv.Notifier.Running() { // not counted: a loop of an earlier test can end just now
		t.Error("the monitor did not start for a new platform")
	}
	_ = context.Background
	_ = regexp.MustCompile
}
