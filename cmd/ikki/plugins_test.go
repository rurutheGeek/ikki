package main

import (
	"archive/zip"
	"bytes"
	"io/fs"
	"mime/multipart"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/rurutheGeek/ikki/internal/config"
)

type zipped struct {
	name, body string
	mode       fs.FileMode
}

func zipOf(t *testing.T, files ...zipped) []byte {
	t.Helper()
	var b bytes.Buffer
	z := zip.NewWriter(&b)
	for _, f := range files {
		h := &zip.FileHeader{Name: f.name, Method: zip.Deflate}
		h.SetMode(f.mode | 0o644)
		w, err := z.CreateHeader(h)
		if err != nil {
			t.Fatal(err)
		}
		w.Write([]byte(f.body))
	}
	z.Close()
	return b.Bytes()
}

const notesJSON = `{"id":"notes","name":{"en":"Notes","ja":"覚え書き"},"version":"1.0","api":1,
	"pages":[{"id":"all","title":"<b>All</b>"}],"home":[{"id":"last","title":"Last notes","page":"all"}],
	"item_tabs":[{"id":"note","title":"Note"}],"quick_actions":[{"id":"add","title":"Add a note"}]}`

func (c *client) upload(zip []byte) resp {
	var b bytes.Buffer
	m := multipart.NewWriter(&b)
	w, _ := m.CreateFormFile("file", "plugin.zip")
	w.Write(zip)
	m.Close()
	req, _ := http.NewRequest("POST", c.a.ts.URL+"/settings/plugins/install", &b)
	req.Header.Set("Content-Type", m.FormDataContentType())
	req.Header.Set("Origin", c.origin)
	return c.do(req)
}

func pluginApp(t *testing.T) (a *app, dir string) {
	data := t.TempDir()
	return newApp(t, func(c *config.Config) { c.DataDir = data }), filepath.Join(data, "plugins")
}

// PL-1: a plugin shows only for the users who turned it on, in the places it
// declares, and never on the page where plugins are turned off.
func TestPluginOnAndOff(t *testing.T) {
	a, _ := pluginApp(t)
	alice, bob := a.client(), a.client()
	alice.signup("alice")
	bob.signup("bob")
	if r := alice.upload(zipOf(t, zipped{name: "notes-main/plugin.json", body: notesJSON}, zipped{name: "notes-main/main.js", body: "export default () => {}"},
		zipped{name: "notes-main/style.css", body: "body{}"})); r.Code != 303 {
		t.Fatalf("install = %d %s", r.Code, r.Body)
	}
	id := alice.open("anime", "1")
	pages := []string{"/", "/item/" + id, "/item/" + id + "/quick", "/settings"}
	for _, p := range pages {
		mustNotContain(t, alice.get(p).Body, "notes")
	}
	if r := alice.get("/p/notes/all"); r.Code != 404 {
		t.Fatalf("page of a plugin that is off = %d", r.Code)
	}
	if r := alice.post("/settings/plugins", "plugin", "notes"); r.Code != 303 {
		t.Fatalf("turn on = %d", r.Code)
	}
	home := alice.get("/").Body
	for _, want := range []string{"/plugins/notes/style.css?v=1.0", `"script":"/plugins/notes/main.js?v=1.0"`, `href="/p/notes/all"`, "&lt;b&gt;All", `data-place="home" data-id="last"`} {
		mustContain(t, home, want)
	}
	mustNotContain(t, home, "<b>All")
	mustContain(t, alice.get("/item/"+id).Body, `data-place="item_tabs" data-id="note" data-item="`+id+`"`)
	mustContain(t, alice.get("/item/"+id+"/quick").Body, `data-plugin="notes" data-action="add"`)
	if r := alice.get("/p/notes/all/some/where"); r.Code != 200 || !strings.Contains(r.Body, `data-rest="some/where"`) {
		t.Fatalf("page = %d", r.Code)
	}
	if r := alice.get("/p/notes/other"); r.Code != 404 {
		t.Fatalf("unknown page = %d", r.Code)
	}
	set := alice.get(pluginsPath).Body
	mustContain(t, set, `href="/p/notes/all"`) // the menu stays as it is
	mustNotContain(t, set, "main.js")
	mustNotContain(t, set, "style.css")
	for _, p := range pages {
		mustNotContain(t, bob.get(p).Body, "notes")
	}
	// the other settings do not touch it
	alice.post("/settings/preferences", "language", "en")
	if !alice.me().Preferences.PluginOn("notes") {
		t.Fatal("saving the settings turned the plugin off")
	}
	alice.post("/settings/plugins")
	mustNotContain(t, alice.get("/").Body, "notes")
}

const pluginsPath = "/settings/plugins"

// PL-2: only an administrator in the browser installs and removes; a bad zip
// changes nothing; an update replaces every file; data outlives a removal.
func TestPluginInstall(t *testing.T) {
	a, dir := pluginApp(t)
	alice, bob := a.client(), a.client()
	alice.signup("alice")
	bob.signup("bob")
	good := zipOf(t, zipped{name: "plugin.json", body: notesJSON}, zipped{name: "main.js", body: "one"}, zipped{name: "lib/old.js", body: "x"})
	if r := bob.upload(good); r.Code != 403 {
		t.Fatalf("install by a normal user = %d", r.Code)
	}
	cross := *alice
	cross.origin = "http://evil.test"
	if r := cross.upload(good); r.Code != 403 {
		t.Fatalf("install from another site = %d", r.Code)
	}
	tok := bearer(t, alice)
	for _, p := range []string{"/install", "/remove"} {
		req, _ := http.NewRequest("POST", a.ts.URL+pluginsPath+p, nil)
		req.Header.Set("Authorization", "Bearer "+tok)
		if r := a.client().do(req); r.Code != 403 {
			t.Fatalf("%s with a token = %d", p, r.Code)
		}
	}
	if _, err := os.Stat(dir); err == nil {
		t.Fatal("a refused upload wrote something")
	}
	if r := alice.upload(good); r.Code != 303 {
		t.Fatalf("install = %d %s", r.Code, r.Body)
	}

	js := zipped{name: "main.js", body: "bad"}
	with := func(from, to string) zipped {
		return zipped{name: "plugin.json", body: strings.Replace(notesJSON, from, to, 1)}
	}
	for name, z := range map[string][]byte{
		"not a zip":         []byte("hello"),
		"no plugin.json":    zipOf(t, js),
		"bad json":          zipOf(t, js, zipped{name: "plugin.json", body: "{"}),
		"no script":         zipOf(t, zipped{name: "plugin.json", body: notesJSON}),
		"path as id":        zipOf(t, js, with(`"notes"`, `"../notes"`)),
		"built-in id":       zipOf(t, js, with(`"notes"`, `"recommendations"`)),
		"newer api":         zipOf(t, js, with(`"api":1`, `"api":99`)),
		"script as link":    zipOf(t, js, with(`"version"`, `"homepage":"javascript:alert(1)","version"`)),
		"unknown home page": zipOf(t, js, with(`"page":"all"`, `"page":"nope"`)),
		"way out":           zipOf(t, js, with("", ""), zipped{name: "../../evil.js", body: "x"}),
		"absolute":          zipOf(t, js, with("", ""), zipped{name: "/evil.js", body: "x"}),
		"backslashes":       zipOf(t, js, with("", ""), zipped{name: `..\..\evil.js`, body: "x"}),
		"link":              zipOf(t, js, with("", ""), zipped{name: "db", body: "../../ikki.db", mode: fs.ModeSymlink}),
	} {
		if r := alice.upload(z); r.Code != 400 {
			t.Errorf("%s = %d", name, r.Code)
		}
		if r := alice.get("/plugins/notes/main.js"); r.Body != "one" {
			t.Fatalf("%s changed the plugin: %q", name, r.Body)
		}
	}
	filepath.WalkDir(filepath.Dir(dir), func(p string, d fs.DirEntry, err error) error {
		if strings.Contains(p, "evil") || strings.Contains(p, ".install") {
			t.Errorf("left behind: %s", p)
		}
		return nil
	})

	al := newAPI(t, a, alice)
	al.must("PUT", "/plugins/notes/data/k", obj{"n": 1}, nil, 200)
	if r := alice.upload(zipOf(t, with(`"1.0"`, `"2.0"`), zipped{name: "main.js", body: "two"})); r.Code != 303 {
		t.Fatalf("update = %d", r.Code)
	}
	if r := alice.get("/plugins/notes/main.js"); r.Body != "two" || !strings.Contains(r.Header.Get("Content-Type"), "javascript") {
		t.Fatalf("after the update: %q %s", r.Body, r.Header.Get("Content-Type"))
	}
	if r := alice.get("/plugins/notes/lib/old.js"); r.Code != 404 {
		t.Fatalf("a file of the old version = %d", r.Code)
	}
	if r := bob.post(pluginsPath+"/remove", "remove", "notes"); r.Code != 403 {
		t.Fatalf("remove by a normal user = %d", r.Code)
	}
	for _, id := range []string{"recommendations", "..", ".", "", "nope"} {
		if r := alice.post(pluginsPath+"/remove", "remove", id); r.Code != 400 {
			t.Fatalf("remove %q = %d", id, r.Code)
		}
	}
	if r := alice.post(pluginsPath+"/remove", "remove", "notes"); r.Code != 303 {
		t.Fatalf("remove = %d", r.Code)
	}
	if code := al.call("GET", "/plugins/notes/data", nil, nil); code != 404 {
		t.Fatalf("data of a removed plugin = %d", code)
	}
	alice.upload(good)
	var v struct{ N int }
	al.must("GET", "/plugins/notes/data/k", nil, &v, 200)
	if v.N != 1 {
		t.Fatal("the data was lost")
	}
}

// PL-3: only the files of a plugin are served, and only to people who are
// logged in; a folder that is not a plugin is reported and hurts nothing.
func TestPluginFiles(t *testing.T) {
	a, dir := pluginApp(t)
	alice := a.client()
	alice.signup("alice")
	os.MkdirAll(filepath.Join(dir, "notes", ".git"), 0o755)
	os.MkdirAll(filepath.Join(dir, "broken"), 0o755)
	os.WriteFile(filepath.Join(dir, "notes", "plugin.json"), []byte(notesJSON), 0o644)
	os.WriteFile(filepath.Join(dir, "notes", "main.js"), []byte("one"), 0o644)
	os.WriteFile(filepath.Join(dir, "notes", ".git", "config"), []byte("secret"), 0o644)
	os.WriteFile(filepath.Join(dir, "secret"), []byte("secret"), 0o644)
	os.Symlink(filepath.Join(dir, "secret"), filepath.Join(dir, "notes", "link.js"))
	page := alice.get(pluginsPath).Body // finds folders put there by hand
	mustContain(t, page, `value="notes"`)
	mustContain(t, page, "<strong>broken</strong>")
	r := alice.get("/plugins/notes/main.js")
	if r.Code != 200 || r.Body != "one" {
		t.Fatalf("main.js = %d", r.Code)
	}
	for _, p := range []string{"link.js", ".git/config", "%2e%2e/secret", "..%2fsecret", "%2fetc%2fpasswd", "", "lib"} {
		if x := alice.get("/plugins/notes/" + p); x.Code == 200 || strings.Contains(x.Body, "secret") {
			t.Errorf("%q = %d %s", p, x.Code, x.Body)
		}
	}
	if x := a.client().get("/plugins/notes/main.js"); x.Code != 303 {
		t.Errorf("without a login = %d", x.Code)
	}
	req, _ := http.NewRequest("GET", a.ts.URL+"/plugins/notes/main.js", nil)
	req.Header.Set("If-None-Match", r.Header.Get("ETag"))
	if x := alice.do(req); x.Code != 304 {
		t.Errorf("unchanged file = %d", x.Code)
	}
	os.WriteFile(filepath.Join(dir, "notes", "main.js"), []byte("two"), 0o644)
	if x := alice.do(req); x.Code != 200 || x.Body != "two" {
		t.Errorf("edited file = %d %q", x.Code, x.Body)
	}
}

// PL-4: what a plugin keeps belongs to one person and one plugin.
func TestPluginData(t *testing.T) {
	a, _ := pluginApp(t)
	alice, bob := a.client(), a.client()
	alice.signup("alice")
	bob.signup("bob")
	alice.upload(zipOf(t, zipped{name: "plugin.json", body: notesJSON}, zipped{name: "main.js", body: "x"}))
	al, bo := newAPI(t, a, alice), newAPI(t, a, bob)
	al.must("PUT", "/plugins/notes/data/set.2026-01-01", []int{1, 2}, nil, 200)
	al.must("PUT", "/plugins/notes/data/set.2026-01-01", []int{3}, nil, 200)
	al.must("PUT", "/plugins/notes/data/none", nil, nil, 400)
	var all map[string]any
	al.must("GET", "/plugins/notes/data", nil, &all, 200)
	if len(all) != 1 || len(all["set.2026-01-01"].([]any)) != 1 {
		t.Fatalf("data = %v", all)
	}
	for prefix, want := range map[string]int{"set.": 1, "other": 0} {
		all = nil
		if al.must("GET", "/plugins/notes/data?prefix="+prefix, nil, &all, 200); len(all) != want {
			t.Errorf("prefix %s = %v", prefix, all)
		}
	}
	for _, x := range []struct {
		who  *api
		path string
		code int
	}{{bo, "/plugins/notes/data/set.2026-01-01", 404}, {al, "/plugins/recommendations/data/set.2026-01-01", 404},
		{al, "/plugins/nope/data", 404}, {al, "/plugins/notes/data/a%20b", 400}} {
		if code := x.who.call("GET", x.path, nil, nil); code != x.code {
			t.Errorf("%s = %d, want %d", x.path, code, x.code)
		}
	}
	bo.must("DELETE", "/plugins/notes/data/set.2026-01-01", nil, nil, 200)
	al.must("GET", "/plugins/notes/data/set.2026-01-01", nil, nil, 200)
	if code := al.call("PUT", "/plugins/notes/data/big", strings.Repeat("x", 2<<20), nil); code != 413 {
		t.Errorf("2 MB = %d", code)
	}
	al.must("DELETE", "/plugins/notes/data/set.2026-01-01", nil, nil, 200)
	al.must("GET", "/plugins/notes/data/set.2026-01-01", nil, nil, 404)

	var one struct{ Enabled bool }
	al.must("PATCH", "/plugins/notes", obj{"enabled": true}, &one, 200)
	var list []pluginOn
	al.must("GET", "/plugins", nil, &list, 200)
	if !one.Enabled || enabled(list) != "genres calendar statistics compare notes" {
		t.Fatalf("list = %+v", list)
	}
}

// PL-5: suggestions come from works that were liked and from others' public
// ratings, never from what is recorded, disliked, hidden or private.
func TestSuggestions(t *testing.T) {
	a := newApp(t)
	alice, bob := a.client(), a.client()
	alice.signup("alice")
	bob.signup("bob")
	liked, bad := alice.open("anime", "1"), alice.open("anime", "2")
	work := func(id, lot, title string, nsfw int) {
		if _, err := a.st.DB.Exec(`INSERT INTO metadata(id, lot, source, identifier, title, is_nsfw) VALUES (?,?,'custom',?,?,?)`, id, lot, id, title, nsfw); err != nil {
			t.Fatal(err)
		}
	}
	link := func(from string, to ...string) {
		for _, x := range to {
			if _, err := a.st.DB.Exec(`INSERT INTO metadata_to_metadata(from_metadata_id, to_metadata_id, relation) VALUES (?,?,'suggestion')`, from, x); err != nil {
				t.Fatal(err)
			}
		}
	}
	work("both", "anime", "Both", 0)
	work("one", "manga", "One", 0)
	work("mixed", "anime", "Mixed", 0)
	work("disliked", "anime", "Disliked", 0)
	work("adult", "anime", "Adult", 1)
	work("again", "anime", "Dungeon Meshi", 0) // recorded from another source
	work("public", "anime", "Public", 0)
	work("private", "anime", "Private", 0)
	work("poor", "anime", "Poor", 0)
	link(liked, "both", "one", "mixed", "adult", "again", bad)
	link(bad, "mixed", "disliked")
	al, bo := newAPI(t, a, alice), newAPI(t, a, bob)
	al.must("POST", "/reviews", obj{"entity_lot": "metadata", "entity_id": liked, "rating": 100}, nil, 200)
	al.must("POST", "/reviews", obj{"entity_lot": "metadata", "entity_id": bad, "rating": 0}, nil, 200)
	bo.must("POST", "/reviews", obj{"entity_lot": "metadata", "entity_id": "both", "rating": 80}, nil, 200)
	bo.must("POST", "/reviews", obj{"entity_lot": "metadata", "entity_id": "public", "rating": 90}, nil, 200)
	bo.must("POST", "/reviews", obj{"entity_lot": "metadata", "entity_id": "poor", "rating": 20}, nil, 200)
	bo.must("POST", "/reviews", obj{"entity_lot": "metadata", "entity_id": "private", "rating": 100, "visibility": "private"}, nil, 200)

	type answer struct {
		Items []struct {
			Item    struct{ ID string }
			Because struct {
				Item struct{ ID, Title string }
				User string
			}
		}
		More bool
	}
	ids := func(q string) (out string, x answer) {
		al.must("GET", "/suggestions"+q, nil, &x, 200)
		for _, i := range x.Items {
			out += i.Item.ID + " "
		}
		return out, x
	}
	got, x := ids("")
	if got != "both public one adult " {
		t.Fatalf("suggestions = %q", got)
	}
	if b := x.Items[0].Because; b.Item.ID != liked || b.Item.Title != "Frieren" {
		t.Errorf("because = %+v", b)
	}
	if b := x.Items[1].Because; b.User != "bob" {
		t.Errorf("because = %+v", b)
	}
	if got, x := ids("?limit=1&offset=1"); got != "public " || !x.More {
		t.Errorf("second = %q %v", got, x.More)
	}
	if got, x := ids("?limit=3&offset=3"); got != "adult " || x.More {
		t.Errorf("last = %q %v", got, x.More)
	}
	if got, _ := ids("?lot=manga"); got != "one " {
		t.Errorf("manga = %q", got)
	}
	al.must("PATCH", "/me", obj{"preferences": obj{"disable_nsfw": true, "disabled_lots": []string{"manga"}}}, nil, 200)
	if got, _ := ids(""); got != "both public " {
		t.Errorf("with settings = %q", got)
	}
	cards := alice.get("/cards?ids=public,nope,both").Body
	if p, b := strings.Index(cards, `data-item="public"`), strings.Index(cards, `data-item="both"`); p < 0 || b < p {
		t.Errorf("cards out of order: %d %d", p, b)
	}
}

type pluginOn struct {
	ID      string
	Enabled bool
}

func enabled(list []pluginOn) string {
	var on []string
	for _, p := range list {
		if p.Enabled {
			on = append(on, p.ID)
		}
	}
	return strings.Join(on, " ")
}
