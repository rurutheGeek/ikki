package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/rurutheGeek/ikki/internal/config"
	"github.com/rurutheGeek/ikki/internal/plugins"
	"github.com/rurutheGeek/ikki/internal/plugins/plugintest"
)

// SV-16: administrators choose from the list of plugins; without the list the
// page still opens.
func TestBrowsePlugins(t *testing.T) {
	var asked atomic.Int32
	down := false
	web := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/eve/notes/HEAD/plugin.json" {
			io.WriteString(w, `{"id":"notes","version":"2.5"}`)
			return
		}
		if r.URL.Path != "/" {
			w.WriteHeader(404)
			return
		}
		asked.Add(1)
		if down {
			w.WriteHeader(503)
			return
		}
		io.WriteString(w, `[{"id":"notes","name":{"en":"Notes","ja":"メモ"},"description":"<b>Writes</b>","author":"eve","github":"https://github.com/eve/notes"},
			{"id":"later","name":"Later","github":"https://github.com/eve/later","ikki":"99"}]`)
	}))
	defer web.Close()
	data := t.TempDir()
	a := newApp(t, func(c *config.Config) { c.DataDir, c.PluginList = data, web.URL })
	a.srv.Plugins.Runner.Version, a.srv.Plugins.Files = "0.1.34", web.URL
	alice, bob := a.client(), a.client()
	alice.signup("alice")
	bob.signup("bob")
	const path = pluginsPath + "/browse"
	mustContain(t, alice.get(pluginsPath).Body, `href="`+path+`"`)
	mustNotContain(t, bob.get(pluginsPath).Body, path)
	if r := bob.get(path); r.Code != 403 {
		t.Errorf("a user gets %d", r.Code)
	}
	if n := asked.Load(); n != 0 {
		t.Errorf("the list was read %d times before anybody opened it", n)
	}
	page := alice.get(path).Body
	mustContain(t, page, `name="github" value="https://github.com/eve/notes"`)
	mustContain(t, page, "&lt;b&gt;Writes")
	mustContain(t, page, "Needs ikki 99")
	mustContain(t, page, "Developer: eve")
	mustContain(t, page, "Version: 2.5")
	// what comes with ikki is there too, each once, and leads to where it is turned on
	settings := alice.get(pluginsPath).Body
	n := 0
	for _, p := range a.srv.Plugins.All() {
		if !p.Native {
			continue
		}
		n++
		mustContain(t, settings, `id="plugin-`+p.ID+`"`)
		if strings.Count(page, `href="`+pluginsPath+`#plugin-`+p.ID+`"`) != 1 {
			t.Errorf("%s is not on the page once", p.ID)
		}
	}
	if got := strings.Count(page, ">Official<"); n < 22 || got != n {
		t.Errorf("%d of %d plugins of ikki are marked", got, n)
	}
	mustNotContain(t, page, `value="https://github.com/eve/later"`)

	alice.upload(zipOf(t, zipped{name: "plugin.json", body: notesJSON}, zipped{name: "main.js", body: "export default () => {}"}))
	page = alice.get(path).Body
	mustContain(t, page, `href="/settings/plugins/notes"`)
	mustNotContain(t, page, `value="https://github.com/eve/notes"`)

	down = true
	if r := alice.get(path); r.Code != 200 || !strings.Contains(r.Body, "could not be loaded") || !strings.Contains(r.Body, "Kavita") {
		t.Errorf("without the list: %d", r.Code)
	}
}

// shopPlugin installs testdata/shop with its host replaced by a server of the
// test, and allows it.
func shopPlugin(t *testing.T, h http.HandlerFunc) *app {
	t.Helper()
	const id = "shop"
	shop := httptest.NewServer(h)
	t.Cleanup(shop.Close)
	a, dir := pluginApp(t)
	a.srv.Plugins.Runner.Program, a.srv.Plugins.Runner.AnyAddress = plugintest.Program(t), true
	os.MkdirAll(filepath.Join(dir, id), 0o755)
	for _, name := range []string{"plugin.json", "server.js"} {
		b, err := os.ReadFile(filepath.Join("testdata", id, name))
		if err != nil {
			t.Fatal(err)
		}
		s := strings.Replace(string(b), `"hosts": ["shop.example"]`, `"hosts": ["`+strings.TrimPrefix(shop.URL, "http://")+`"]`, 1)
		s = strings.Replace(s, `SHOP = "https://shop.example"`, `SHOP = "`+shop.URL+`"`, 1)
		if err := os.WriteFile(filepath.Join(dir, id, name), []byte(s), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	t.Cleanup(func() { a.srv.Plugins.Stop(id) })
	a.srv.Plugins.Load()
	p := a.srv.Plugins.Get(id)
	if p == nil {
		t.Fatalf("the plugin does not load: %+v", a.srv.Plugins.Problems())
	}
	if err := a.srv.Plugins.SetState(t.Context(), id, plugins.State{On: true, Hosts: p.Hosts}); err != nil {
		t.Fatal(err)
	}
	a.srv.ApplyPlugins()
	a.srv.Integrations.FindGames = func(_ context.Context, shop string, numbers []string, titles map[string]string) (map[string][]string, error) {
		out := map[string][]string{}
		for i, n := range numbers {
			if titles[n] != "Unknown Game" {
				out[n] = []string{fmt.Sprint(9000 + i)}
			}
		}
		return out, nil
	}
	return a
}

// logins plays the tokens of a store: a code works once, and every refresh
// makes the token before it useless.
type logins struct {
	n    int
	used bool
	over bool
}

func (l *logins) token(t *testing.T, w http.ResponseWriter, r *http.Request) {
	if r.URL.RawQuery != "" {
		t.Errorf("a secret is in the address: %s", r.URL.RawQuery)
	}
	b, _ := io.ReadAll(r.Body)
	q, _ := url.ParseQuery(string(b))
	ok := q.Get("grant_type") == "authorization_code" && q.Get("code") == "g00dc0de" && !l.used ||
		q.Get("grant_type") == "refresh_token" && q.Get("refresh_token") == fmt.Sprint("refresh", l.n) && !l.over
	if !ok {
		w.WriteHeader(400)
		fmt.Fprint(w, `{"error":"invalid_grant"}`)
		return
	}
	l.used = true
	l.n++
	fmt.Fprintf(w, `{"access_token":"access%d","refresh_token":"refresh%d"}`, l.n, l.n)
}

func (l *logins) in(w http.ResponseWriter, r *http.Request) bool {
	if strings.EqualFold(r.Header.Get("Authorization"), fmt.Sprint("bearer access", l.n)) {
		return true
	}
	http.Redirect(w, r, "/login", 302)
	return false
}

// library goes through the settings page: a code that is refused, one that
// works, two runs, and a login that ended.
func library(t *testing.T, a *app, l *logins, provider, code string, titles []string) {
	t.Helper()
	c := a.client()
	c.signup("alice")
	page := c.get("/settings/integrations").Body
	mustContain(t, page, "Log in to the service")
	mustContain(t, page, `name="`+provider+`_code" type="text"`)
	create := func(code string) resp {
		return c.post("/settings/integrations", "action", "create", "provider", provider, provider+"_code", code)
	}
	if r := create("wr0ng"); r.Code != 400 || !strings.Contains(r.Body, "could not be created") || !strings.Contains(r.Body, "log in again") {
		t.Errorf("create with a wrong code = %d", r.Code)
	}
	if r := create(code); r.Code != 303 {
		t.Fatalf("create = %d %s", r.Code, r.Body)
	}
	settings := func() (id string, m map[string]string) {
		t.Helper()
		var s string
		if err := a.st.DB.QueryRow(`SELECT id, settings FROM integration`).Scan(&id, &s); err != nil {
			t.Fatal(err)
		}
		json.Unmarshal([]byte(s), &m)
		return
	}
	id, m := settings()
	if len(m) != 1 || m["_session"] != `{"refresh_token":"refresh1"}` {
		t.Errorf("kept %v", m)
	}
	run := func() (bool, string) {
		t.Helper()
		c.post("/settings/integrations", "action", "run", "id", id)
		var ok bool
		var msg string
		a.st.DB.QueryRow(`SELECT ok, message FROM integration_log ORDER BY created_on DESC, rowid DESC LIMIT 1`).Scan(&ok, &msg)
		return ok, msg
	}
	if ok, msg := run(); !ok || msg != fmt.Sprintf("%d updated; not found: Unknown Game", len(titles)) {
		t.Fatalf("run = %v %q", ok, msg)
	}
	list := c.get("/media/video_game").Body
	for _, x := range titles {
		mustContain(t, list, x)
	}
	if ok, msg := run(); !ok || !strings.HasPrefix(msg, "0 updated") {
		t.Errorf("again = %v %q", ok, msg)
	}
	if _, m := settings(); m["_session"] != `{"refresh_token":"refresh3"}` {
		t.Errorf("kept %v", m)
	}
	mustNotContain(t, c.get("/settings/integrations").Body, "refresh3")
	l.over = true
	if ok, msg := run(); ok || !strings.Contains(msg, "has ended") {
		t.Errorf("without a login = %v %q", ok, msg)
	}
	c.post("/settings/integrations", "action", "delete", "id", id)
	var n int
	a.st.DB.QueryRow(`SELECT (SELECT count(*) FROM integration) + (SELECT count(*) FROM plugin_data WHERE value LIKE '%refresh%') + (SELECT count(*) FROM integration_log)`).Scan(&n)
	if n != 0 {
		t.Error("something of the login is left")
	}
}

// SV-17: a store with a login, from the login to the collection.
func TestStoreWithLogin(t *testing.T) {
	l := &logins{}
	a := shopPlugin(t, func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/token":
			l.token(t, w, r)
		case l.in(w, r):
			fmt.Fprint(w, `[{"id":1,"title":"First Game"},{"id":2,"title":"Second Game"},{"id":3,"title":"Unknown Game"}]`)
		}
	})
	library(t, a, l, "shop_library", "g00dc0de", []string{"First Game", "Second Game"})
}
