package main

import (
	"net/http"
	"path/filepath"
	"strings"
	"testing"

	"github.com/rurutheGeek/ikki/internal/integrations"
	"github.com/rurutheGeek/ikki/internal/plugins"
)

// turnOn turns on parts of ikki that are off at first, as an administrator does.
func (a *app) turnOn(ids ...string) {
	a.t.Helper()
	for _, id := range ids {
		if p := a.srv.Plugins.Get(id); p == nil || !p.Native {
			a.t.Fatalf("there is no plugin %q", id)
		}
		if err := a.srv.Plugins.SetState(a.t.Context(), id, plugins.State{On: true}); err != nil {
			a.t.Fatal(err)
		}
	}
	a.srv.ApplyPlugins()
}

// PN-1: every integration and every notification platform belongs to one plugin.
func TestNativePlugins(t *testing.T) {
	a := newApp(t)
	var links, all []string
	for _, p := range a.srv.Plugins.All() {
		if !p.Native {
			continue
		}
		for _, l := range []string{"en", "ja"} {
			if n := p.Name.In(l); n == "" || strings.Contains(n, ".") {
				t.Errorf("%s has no name in %s: %q", p.ID, l, n)
			}
		}
		for _, x := range p.Integrations {
			links = append(links, x.ID)
			a.turnOn(p.ID)
			if k := a.srv.Integrations.Kind(x.ID); k != x.Kind {
				t.Errorf("%s is a %q, not a %q", x.ID, k, x.Kind)
			}
		}
	}
	reg := &integrations.Service{}
	reg.Register(allIntegrations(a.srv.Registry)...)
	all = reg.Providers()
	if len(all) != len(links) {
		t.Fatalf("integrations %v, in plugins %v", all, links)
	}
	if got := a.srv.Integrations.Providers(); strings.Join(got, ",") != strings.Join(all, ",") {
		t.Fatalf("%v != %v", got, all)
	}
}

// PN-2: integrations and platforms are off at first. Only an administrator in
// the browser turns them on, and turning them off keeps what people set up.
func TestIntegrationPlugins(t *testing.T) {
	a := newApp(t)
	alice, bob := a.client(), a.client()
	alice.signup("alice")
	bob.signup("bob")
	mustNotContain(t, bob.get("/settings/integrations").Body, `name="provider"`)
	mustNotContain(t, bob.get("/settings/integrations").Body, `/settings/plugins#server`)
	mustContain(t, alice.get("/settings/integrations").Body, `/settings/plugins#server`)
	mustNotContain(t, bob.get("/settings/notifications").Body, `name="lot"`)
	count := func(table string) (n int) {
		a.st.DB.QueryRow(`SELECT count(*) FROM ` + table).Scan(&n)
		return n
	}
	bob.post("/settings/integrations", "action", "create", "provider", "jellyfin_sink")
	bob.post("/settings/notifications", "action", "add", "lot", "ntfy", "ntfy_topic", "x")
	if count("integration")+count("notification_platform") != 0 {
		t.Fatal("something that is off was set up")
	}

	on := []string{"for", "server", "server", "jellyfin", "server", "ntfy"}
	mustNotContain(t, bob.get(pluginsPath).Body, `name="server"`)
	if r := bob.post(pluginsPath, on...); r.Code != 403 {
		t.Fatalf("a normal user = %d", r.Code)
	}
	req, _ := http.NewRequest("POST", a.ts.URL+pluginsPath, strings.NewReader("for=server&server=jellyfin"))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Authorization", "Bearer "+bearer(t, alice))
	if r := a.client().do(req); r.Code != 403 {
		t.Fatalf("a token = %d", r.Code)
	}
	if r := alice.post(pluginsPath, on...); r.Code != 303 {
		t.Fatalf("an administrator = %d", r.Code)
	}
	page := bob.get("/settings/integrations").Body
	mustContain(t, page, `value="jellyfin_sink"`)
	mustNotContain(t, page, `value="kavita"`)
	mustContain(t, bob.get("/settings/notifications").Body, `value="ntfy"`)
	bob.post("/settings/integrations", "action", "create", "provider", "jellyfin_sink")
	bob.post("/settings/notifications", "action", "add", "lot", "ntfy", "ntfy_topic", "x")
	var id string
	a.st.DB.QueryRow(`SELECT id FROM integration`).Scan(&id)
	hook := func() int { // 400: it reads the request, which is empty

		r, err := http.Post(a.ts.URL+"/hooks/"+id, "application/json", strings.NewReader(`{}`))
		if err != nil {
			t.Fatal(err)
		}
		r.Body.Close()
		return r.StatusCode
	}
	if c := hook(); c != 400 {
		t.Fatalf("webhook = %d", c)
	}

	alice.post(pluginsPath, "for", "server")
	if c := hook(); c != 404 {
		t.Fatalf("webhook of a plugin that is off = %d", c)
	}
	mustContain(t, bob.get("/settings/integrations").Body, "Plugin off")
	mustContain(t, bob.get("/settings/notifications").Body, "Plugin off")
	alice.post(pluginsPath, on...)
	mustNotContain(t, bob.get("/settings/integrations").Body, "Plugin off")
	if hook() != 400 || count("integration") != 1 || count("notification_platform") != 1 {
		t.Fatal("turning it on again did not bring it back")
	}
	// the other form of the page changes nothing here
	alice.post(pluginsPath, "plugin", "recommendations")
	if !a.srv.Plugins.State("jellyfin").On {
		t.Fatal("turned off by the other form")
	}
	if r := alice.get(pluginsPath + "/jellyfin"); r.Code != 404 {
		t.Fatalf("a page about a part of ikki = %d", r.Code)
	}
}

// PN-3: what was set up before the update stays on.
func TestIntegrationPluginsAfterUpdate(t *testing.T) {
	path := filepath.Join(t.TempDir(), "ikki.db")
	a := openApp(t, path)
	c := a.client()
	c.signup("alice")
	a.turnOn("jellyfin", "generic-json", "email")
	c.post("/settings/integrations", "action", "create", "provider", "jellyfin_sink")
	c.post("/settings/integrations", "action", "create", "provider", "generic_json_sink")
	c.post("/settings/notifications", "action", "add", "lot", "email", "email_to", "a@b.test")
	// back to the database of 0.1.28
	exec := func(q string) {
		t.Helper()
		if _, err := a.st.DB.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	exec(`DROP TABLE plugin_data`)
	exec(`DELETE FROM app_setting WHERE key LIKE 'plugin.%'`)
	exec(`DELETE FROM schema_migration WHERE name LIKE '0007%'`)
	a.st.DB.Close()

	b := openApp(t, path)
	var on []string
	for _, p := range b.srv.Plugins.All() {
		if p.OnServer() && b.srv.Plugins.State(p.ID).On {
			on = append(on, p.ID)
		}
	}
	if strings.Join(on, ",") != "jellyfin,generic-json,email" {
		t.Fatalf("on after the update: %v", on)
	}
}

// PN-4: the features are on at first. A user who turns one off sees neither its
// page nor links to it; the others keep it.
func TestFeaturePlugins(t *testing.T) {
	a := newApp(t)
	alice, bob := a.client(), a.client()
	alice.signup("alice")
	bob.signup("bob")
	id := alice.open("anime", "1")
	var genre string
	a.st.DB.QueryRow(`SELECT id FROM genre LIMIT 1`).Scan(&genre)
	pages := []string{"/genres", "/genres/" + genre, "/calendar", "/statistics", "/compare"}
	for _, p := range pages {
		if r := alice.get(p); r.Code != 200 {
			t.Fatalf("%s = %d", p, r.Code)
		}
	}
	mustContain(t, alice.get("/item/"+id).Body, `href="/genres/`)
	mustContain(t, alice.get("/user/"+bob.me().ID).Body, `href="/compare?user=`)

	alice.post("/settings/preferences", "language", "en", "menu", "genres", "lots", "anime") // hides the others from the menu only
	if r := alice.get("/calendar"); r.Code != 200 {
		t.Fatalf("a page hidden from the menu = %d", r.Code)
	}
	alice.post(pluginsPath) // nothing ticked
	for _, p := range pages {
		if r := alice.get(p); r.Code != 404 {
			t.Errorf("%s turned off = %d", p, r.Code)
		}
		if r := bob.get(p); r.Code != 200 {
			t.Errorf("%s of another user = %d", p, r.Code)
		}
	}
	for _, p := range []string{"/", "/settings", "/item/" + id, "/user/" + bob.me().ID} {
		body := alice.get(p).Body
		for _, no := range []string{`"/genres`, `"/calendar`, `"/statistics`, `"/compare`} {
			mustNotContain(t, body, "href="+no)
		}
	}
	mustNotContain(t, alice.get("/settings").Body, `value="calendar"`)

	alice.post(pluginsPath, "plugin", "calendar") // also back in the menu
	mustContain(t, alice.get("/").Body, `href="/calendar"`)
	mustNotContain(t, alice.get("/").Body, `href="/statistics"`)

	x := newAPI(t, a, alice)
	var p struct{ Enabled bool }
	x.must("PATCH", "/plugins/statistics", obj{"enabled": true}, &p, 200)
	if !p.Enabled || alice.get("/statistics").Code != 200 {
		t.Fatal("turning it on by the API")
	}
}
