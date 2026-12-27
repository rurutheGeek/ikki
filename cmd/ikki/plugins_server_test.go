package main

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/rurutheGeek/ikki/internal/media"
	"github.com/rurutheGeek/ikki/internal/plugins/plugintest"
	"github.com/rurutheGeek/ikki/internal/store"
)

func TestMain(m *testing.M) { plugintest.Main(m) }

const shelfJSON = `{"id":"shelf","name":"Shelf","version":"1.0","api":1,"hosts":["127.0.0.1:PORT"],
	"settings":[{"name":"token","label":"Token","type":"password","required":true}],
	"sources":[{"id":"shelf_db","name":{"en":"Shelf DB","ja":"本棚DB"},"site":"https://shelf.example","lots":["book","manga"]},
		{"id":"anilist","name":"Mine","lots":["anime"]}],
	"integrations":[{"id":"shelf_hook","name":"Shelf hook","kind":"sink","fields":[{"name":"who","label":"Account"}]},
		{"id":"shelf_sync","name":"Shelf sync","kind":"yank","fields":[{"name":"base_url","label":"Address","type":"url","required":true}]},
		{"id":"shelf_push","name":"Shelf push","kind":"push"}],
	"importers":[{"id":"shelf_csv","name":"Shelf CSV","fields":[{"name":"file","label":"CSV","type":"file","required":true}]}],
	"notifications":[{"id":"shelf_bell","name":"Shelf bell","fields":[{"name":"room","label":"Room","required":true}]}]}`

const shelfJS = `
const base = "http://127.0.0.1:PORT";
ikki.source("shelf_db", {
  async search({ lot, query, page }) {
    const { list } = await ikki.json(base + "/search?" + new URLSearchParams({ lot, query, page }), { headers: { authorization: ikki.settings.token } });
    return { items: list.map((x) => ({ identifier: x, title: "Book " + x, image: "javascript:alert(1)" })).concat({ title: "no id" }), has_next: true };
  },
  details({ lot, identifier }) {
    if (identifier === "none") return null;
    if (identifier === "busy") throw Object.assign(new Error("busy"), { status: 429, retry_after: 9 });
    return { lot: "movie", title: "Book " + identifier, description: ikki.text("<b>About</b>"), images: ["https://x.example/a.png", "file:///a"], genres: ["Drama"],
      people: [{ identifier: "p1", name: "Ann", role: "Author" }], specifics: { pages: 200 }, suggestions: [{ identifier: "s1", title: "Next" }] };
  },
  person: ({ identifier }) => ({ name: "Ann", description: "Writes.", works: [{ item: { identifier: "b9", title: "Book b9" }, role: "Author" }] }),
});
ikki.integration("shelf_hook", ({ body, settings, query, headers }) => {
  const x = JSON.parse(body);
  if (x.who !== settings.who) return [];
  return [{ lot: "book", source: "shelf_db", identifier: x.id, title: "Hooked", progress: x.percent, watched_on: query.from + headers["x-a"] }];
});
ikki.integration("shelf_sync", async ({ settings, since }) => {
  const { id } = await ikki.json(settings.base_url + "/reading");
  return [{ lot: "book", source: "shelf_db", identifier: id, title: "Synced", progress: 100, overall: true }];
});
ikki.integration("shelf_push", async ({ event }) => { await ikki.json(base + "/pushed", { body: event }); });
ikki.importer("shelf_csv", async ({ file }) => ({
  metadata: (await file.text()).trim().split("\n").map((l) => l.split(",")).map(([id, title, rating]) => ({
    lot: "book", source: "shelf_db", identifier: id, source_id: title, reviews: [{ rating: Number(rating) }], seen_history: [{ ended_on: new Date("2024-05-06") }], collections: [] })),
}));
ikki.notification("shelf_bell", ({ settings, title, message }) => ikki.json(base + "/bell", { body: { room: settings.room, title, message } }));
ikki.method("hello", async (args, { user, data }) => { await data.set("said", args); return { hello: user.name, admin: user.admin, args }; });
ikki.method("nope", () => { throw Object.assign(new Error("not today"), { status: 409 }); });
`

// shelfApp has the plugin above, and a server it talks to.
func shelfApp(t *testing.T) (a *app, said chan string) {
	said = make(chan string, 20)
	web := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/search":
			said <- r.URL.RawQuery + " " + r.Header.Get("Authorization")
			fmt.Fprint(w, `{"list":["b1","b2"]}`)
		case "/reading":
			fmt.Fprint(w, `{"id":"b3"}`)
		default:
			said <- r.URL.Path + " " + string(b)
			fmt.Fprint(w, `{}`)
		}
	}))
	t.Cleanup(web.Close)
	port := web.URL[strings.LastIndex(web.URL, ":")+1:]
	a, dir := pluginApp(t)
	a.srv.Plugins.Runner.Program = plugintest.Program(t)
	t.Cleanup(func() { a.srv.Plugins.Stop("shelf") })
	os.MkdirAll(filepath.Join(dir, "shelf"), 0o755)
	for name, body := range map[string]string{"plugin.json": shelfJSON, "server.js": shelfJS} {
		if err := os.WriteFile(filepath.Join(dir, "shelf", name), []byte(strings.ReplaceAll(body, "PORT", port)), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return a, said
}

func waitFor(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for end := time.Now().Add(10 * time.Second); !ok(); time.Sleep(20 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal("waited in vain for " + what)
		}
	}
}

func hear(t *testing.T, said chan string, parts ...string) {
	t.Helper()
	select {
	case s := <-said:
		for _, p := range parts {
			mustContain(t, s, p)
		}
	case <-time.After(10 * time.Second):
		t.Fatalf("nobody asked for %v", parts)
	}
}

// SV-8: the server part does nothing until an administrator, in the browser,
// saw where it connects to and allowed it. Its keys are never shown.
func TestServerPartNeedsPermission(t *testing.T) {
	a, _ := shelfApp(t)
	alice, bob := a.client(), a.client()
	alice.signup("alice")
	bob.signup("bob")
	path := pluginsPath + "/shelf"
	page := alice.get(path).Body
	for _, want := range []string{"127.0.0.1:", "Shelf DB", "Shelf sync", "Shelf CSV", "Shelf bell", `value="allow"`, `name="set_token"`} {
		mustContain(t, page, want)
	}
	mustContain(t, alice.get(pluginsPath).Body, `href="`+path+`"`)
	mustNotContain(t, bob.get(pluginsPath).Body, "Shelf") // nothing for users to turn on
	idle := func() {
		t.Helper()
		if a.srv.Plugins.Running("shelf") {
			t.Fatal("the plugin runs")
		}
		if _, ok := a.srv.Registry.Get("shelf_db"); ok {
			t.Fatal("its source is offered")
		}
		for _, p := range []string{"/settings/integrations", "/settings/imports", "/settings/notifications", "/media/book/search"} {
			mustNotContain(t, alice.get(p).Body, "Shelf")
		}
	}
	idle()
	allow := []string{"action", "allow", "set_token", "t0ken", "local", "127.0.0.1:" + strings.Split(strings.Split(page, "127.0.0.1:")[1], "<")[0]}
	if r := bob.post(path, allow...); r.Code != 403 {
		t.Fatalf("a user allows = %d", r.Code)
	}
	if r := alice.post(path, "action", "allow", "local", ""); r.Code != 400 {
		t.Fatalf("without the token = %d", r.Code)
	}
	if r := alice.post(path, "action", "allow", "set_token", "x", "local", "*"); r.Code != 400 {
		t.Fatalf("every address = %d", r.Code)
	}
	idle()
	if r := alice.post(path, allow...); r.Code != 303 {
		t.Fatalf("allow = %d %s", r.Code, r.Body)
	}
	if a.srv.Plugins.Running("shelf") {
		t.Fatal("it runs before anybody used it")
	}
	page = alice.get(path).Body
	mustNotContain(t, page, "t0ken")
	mustContain(t, page, "anilist") // its second source has a name of ikki's
	if src := a.srv.Registry.SourcesFor(media.Anime); len(src) != 1 {
		t.Fatalf("sources of anime = %v", src)
	}
	alice.post(path, append([]string{"action", "save", "set_token", ""}, allow[4:]...)...) // empty: stays
	if v := a.srv.Plugins.State("shelf").Values["token"]; v != "t0ken" {
		t.Fatalf("token = %q", v)
	}
	mustContain(t, alice.get("/credits").Body, "https://shelf.example")
	alice.post(path, "action", "forbid")
	idle()
}

func allowShelf(t *testing.T, a *app) {
	t.Helper()
	a.srv.Plugins.Runner.AnyAddress = true
	p := a.srv.Plugins.Get("shelf")
	if p == nil {
		a.srv.Plugins.Load()
		p = a.srv.Plugins.Get("shelf")
	}
	st := a.srv.Plugins.State("shelf")
	st.On, st.Hosts, st.Values = true, p.Hosts, map[string]string{"token": "t0ken"}
	if err := a.srv.Plugins.SetState(t.Context(), "shelf", st); err != nil {
		t.Fatal(err)
	}
	a.srv.ApplyPlugins()
}

// SV-9: a source of a plugin works like ikki's own: search, details, people,
// errors. Without the plugin its works stay.
func TestPluginSource(t *testing.T) {
	a, said := shelfApp(t)
	alice := a.client()
	alice.signup("alice")
	allowShelf(t, a)
	page := alice.get("/media/book/search?source=shelf_db&q=x+y&page=2").Body
	hear(t, said, "lot=book&query=x+y&page=2 t0ken")
	mustContain(t, page, "Book b2")
	mustContain(t, page, "Shelf DB")
	mustNotContain(t, page, "javascript:alert")
	mustNotContain(t, page, "no id")

	ref := func(id string) media.SearchItem {
		return media.SearchItem{Lot: media.Book, Source: "shelf_db", Identifier: id, Title: "x"}
	}
	mid, err := a.st.EnsurePartial(t.Context(), ref("b1"))
	if err != nil {
		t.Fatal(err)
	}
	item := alice.get("/item/" + mid).Body
	for _, want := range []string{"Book b1", "About", "Ann", "Drama", "Next", "https://x.example/a.png"} {
		mustContain(t, item, want)
	}
	mustNotContain(t, item, "file:///a")
	m, _ := a.st.Metadata(t.Context(), mid)
	if m.Lot != media.Book || m.Specifics.Pages != 200 || m.IsPartial {
		t.Fatalf("%+v", m)
	}
	at := strings.Index(item, "/person/")
	mustContain(t, alice.get(item[at:at+strings.IndexByte(item[at:], '"')]).Body, "Writes.")

	if err := a.srv.FillDetails(t.Context(), must(a.st.EnsurePartial(t.Context(), ref("busy")))); err == nil || !strings.Contains(err.Error(), "busy") {
		t.Fatal(err)
	}
	if err := a.srv.FillDetails(t.Context(), must(a.st.EnsurePartial(t.Context(), ref("none")))); err != media.ErrNotFound {
		t.Fatal(err)
	}
	a.srv.Plugins.Remove("shelf")
	a.srv.ApplyPlugins()
	item = alice.get("/item/" + mid).Body
	mustContain(t, item, "Book b1")
	mustContain(t, item, "shelf_db")
}

func must[T any](v T, err error) T {
	if err != nil {
		panic(err)
	}
	return v
}

// SV-10: integrations, importers and notifications of a plugin.
func TestPluginLinks(t *testing.T) {
	a, said := shelfApp(t)
	alice := a.client()
	u := alice.signup("alice")
	allowShelf(t, a)
	ctx := t.Context()
	seen := func(id string) *store.Seen {
		m, err := a.st.MetadataBySource(ctx, "shelf_db", media.Book, id)
		if err != nil {
			return nil
		}
		return a.st.LatestSeen(ctx, u.ID, m.ID)
	}
	mustContain(t, alice.get("/settings/integrations").Body, "Shelf sync")
	mustContain(t, alice.get("/settings/integrations").Body, "Account")
	for _, kv := range [][]string{{"shelf_hook", "shelf_hook_who", "ann"}, {"shelf_push"}, {"shelf_sync", "shelf_sync_base_url", "http://" + a.srv.Plugins.Get("shelf").Hosts[0]}} {
		alice.post("/settings/integrations", append([]string{"action", "create", "provider"}, kv...)...)
	}
	list, _ := a.srv.Integrations.List(ctx, u.ID)
	if len(list) != 3 {
		t.Fatalf("integrations = %d", len(list))
	}
	id := map[string]string{}
	for _, it := range list {
		id[it.Provider] = it.ID
	}
	for who, want := range map[string]string{"bob": "ignored", "ann": "ok"} {
		req, _ := http.NewRequest("POST", a.ts.URL+"/hooks/"+id["shelf_hook"]+"?from=App", strings.NewReader(`{"who":"`+who+`","id":"b1","percent":40}`))
		req.Header.Set("X-A", "!")
		if r := a.client().do(req); r.Body != want {
			t.Fatalf("%s: %d %s", who, r.Code, r.Body)
		}
	}
	if s := seen("b1"); s == nil || s.Progress != 40 || s.ProviderWatchedOn != "App!" {
		t.Fatalf("hook: %+v", s)
	}
	if err := a.srv.Integrations.RunNow(ctx, u.ID, id["shelf_sync"]); err != nil {
		t.Fatal(err)
	}
	if s := seen("b3"); s == nil || s.State != media.Completed {
		t.Fatalf("sync: %+v", s)
	}
	m, _ := a.st.MetadataBySource(ctx, "shelf_db", media.Book, "b1")
	alice.post("/collections/"+must(a.st.SystemCollection(ctx, u.ID, "owned"))+"/add", "entity_id", m.ID, "entity_lot", "metadata")
	hear(t, said, "/pushed", `"kind":"collection_add"`, `"collection_system":"owned"`, `"identifier":"b1"`)

	jid, err := a.srv.Imports.Start(u.ID, "shelf_csv", map[string]string{}, strings.NewReader("c1,本,80\nc2,Two,60\n"))
	if err != nil {
		t.Fatal(err)
	}
	waitFor(t, "the import", func() bool { return !a.srv.Imports.Running(u.ID) })
	rs, _ := a.srv.Imports.Reports(ctx, u.ID)
	if len(rs) != 1 || rs[0].ID != jid || rs[0].Result.Reviews != 2 || rs[0].Result.Seen != 2 {
		t.Fatalf("import: %+v", rs)
	}

	alice.post("/settings/notifications", "action", "add", "lot", "shelf_bell") // no room
	alice.post("/settings/notifications", "action", "add", "lot", "shelf_bell", "shelf_bell_room", "hall")
	ps, _ := a.srv.Notifier.Platforms(ctx, u.ID)
	if len(ps) != 1 {
		t.Fatalf("platforms = %+v", ps)
	}
	a.srv.Notifier.ToUser(ctx, u.ID, store.Notification{Kind: "news", Message: "news"})
	hear(t, said, `/bell {"room":"hall","title":"ikki","message":"news"}`)

	// without the plugin they stay, and say so
	a.srv.Plugins.SetState(ctx, "shelf", a.srv.Plugins.State("nobody"))
	a.srv.ApplyPlugins()
	mustContain(t, alice.get("/settings/integrations").Body, "shelf_hook")
	mustContain(t, alice.get("/settings/notifications").Body, "shelf_bell")
	mustContain(t, alice.get("/settings/imports").Body, "shelf_csv")
	if err := a.srv.Integrations.RunNow(ctx, u.ID, id["shelf_sync"]); err == nil {
		t.Fatal("an integration without its plugin ran")
	}
}

// SV-11: the methods of a plugin, for its own script and the API.
func TestPluginMethods(t *testing.T) {
	a, _ := shelfApp(t)
	alice, bob := a.client(), a.client()
	alice.signup("alice")
	bob.signup("bob")
	ask := func(c *client, name, body string) resp {
		req, _ := http.NewRequest("POST", a.ts.URL+"/api/v1/plugins/shelf/call/"+name, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Origin", a.ts.URL)
		return c.do(req)
	}
	a.srv.Plugins.Load()
	if r := ask(bob, "hello", "1"); r.Code != 403 {
		t.Fatalf("not allowed yet = %d", r.Code)
	}
	allowShelf(t, a)
	if r := ask(bob, "hello", `{"a":[1]}`); r.Code != 200 || strings.TrimSpace(r.Body) != `{"hello":"bob","admin":false,"args":{"a":[1]}}` {
		t.Fatalf("%d %s", r.Code, r.Body)
	}
	mustContain(t, bob.get("/api/v1/plugins/shelf/data").Body, `"said"`)
	mustNotContain(t, alice.get("/api/v1/plugins/shelf/data").Body, `"said"`)
	for name, want := range map[string]int{"nope": 409, "missing": 404} {
		if r := ask(bob, name, ""); r.Code != want {
			t.Errorf("%s = %d %s", name, r.Code, r.Body)
		}
	}
	if r := ask(bob, "hello", "{"); r.Code != 400 {
		t.Errorf("bad json = %d", r.Code)
	}
	if r := ask(a.client(), "hello", ""); r.Code != 401 {
		t.Errorf("nobody = %d", r.Code)
	}
}
