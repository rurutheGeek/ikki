package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/rurutheGeek/ikki/internal/db"
	"github.com/rurutheGeek/ikki/internal/store"
	"github.com/rurutheGeek/ikki/internal/transfer"
)

func (c *client) importFile(source, name string, content []byte) resp {
	c.a.t.Helper()
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	mw.WriteField("source", source)
	fw, _ := mw.CreateFormFile("file", name)
	fw.Write(content)
	mw.Close()
	req, _ := http.NewRequest("POST", c.a.ts.URL+"/settings/imports", &buf)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	req.Header.Set("Origin", c.a.ts.URL)
	return c.do(req)
}

// waitImports waits until no import of the user runs and returns the reports' errors.
func waitImports(t *testing.T, a *app, userID string) []string {
	t.Helper()
	for end := time.Now().Add(10 * time.Second); time.Now().Before(end); time.Sleep(10 * time.Millisecond) {
		if !a.srv.Imports.Running(userID) {
			rs, _ := a.srv.Imports.Reports(context.Background(), userID)
			var errs []string
			for _, r := range rs {
				errs = append(errs, r.Error)
			}
			return errs
		}
	}
	t.Fatal("import did not finish")
	return nil
}

// counts what a user has, in a form that ignores ids and times.
func summary(t *testing.T, a *app, userID string) string {
	t.Helper()
	var parts []string
	for _, q := range []string{
		`SELECT m.title||':'||s.state||':'||s.progress||':'||s.extra FROM seen s JOIN metadata m ON m.id = s.metadata_id WHERE s.user_id = ? ORDER BY 1`,
		`SELECT m.title||':'||coalesce(r.rating,'')||':'||coalesce(r.text,'')||':'||r.visibility FROM review r JOIN metadata m ON m.id = r.entity_id WHERE r.user_id = ? ORDER BY 1`,
		`SELECT c.name||':'||m.title FROM collection_entity e JOIN collection c ON c.id = e.collection_id JOIN metadata m ON m.id = e.entity_id WHERE c.user_id = ? ORDER BY 1`,
	} {
		rows, err := a.st.DB.Query(q, userID)
		if err != nil {
			t.Fatal(err)
		}
		for rows.Next() {
			var s string
			rows.Scan(&s)
			parts = append(parts, s)
		}
		rows.Close()
	}
	return strings.Join(parts, "\n")
}

// TR-1, TR-3: export, import into another account, the same again: equal, no doubles.
func TestExportImportRoundTrip(t *testing.T) {
	a := newApp(t)
	alice, bob := a.client(), a.client()
	ua := alice.signup("alice")
	ub := bob.signup("bob")
	f := alice.open("anime", "1")
	m := alice.open("manga", "m1")
	s := alice.open("show", "s1")
	alice.post("/item/"+f+"/seen", "state", "completed")
	alice.post("/item/"+m+"/seen", "state", "in_progress", "chapter", "12.5")
	alice.post("/item/"+s+"/seen", "state", "in_progress", "season", "1", "episode", "3")
	alice.post("/review", "entity_id", f, "rating", "5", "text", "best", "visibility", "public")
	alice.post("/review", "entity_id", m, "rating", "3", "text", "mine only", "visibility", "private")
	alice.post("/collections", "name", "Fantasy")
	var col string
	a.st.DB.QueryRow(`SELECT id FROM collection WHERE name = 'Fantasy'`).Scan(&col)
	alice.post("/collections/"+col+"/add", "entity_id", f)

	r := alice.get("/settings/export")
	if r.Code != 200 || !strings.Contains(r.Header.Get("Content-Disposition"), "attachment") {
		t.Fatalf("export = %d %v", r.Code, r.Header)
	}
	var check map[string]any
	if err := json.Unmarshal([]byte(r.Body), &check); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		if r := bob.importFile("generic_json", "export.json", []byte(r.Body)); r.Code != http.StatusSeeOther {
			t.Fatalf("import = %d", r.Code)
		}
		if errs := waitImports(t, a, ub.ID); errs[0] != "" {
			t.Fatalf("import error: %v", errs)
		}
	}
	want, got := summary(t, a, ua.ID), summary(t, a, ub.ID)
	if want == "" || want != got {
		t.Fatalf("after import\nalice:\n%s\nbob:\n%s", want, got)
	}
}

// TR-9: what no source knows, and entries that look alike, are in the file too.
func TestExportLosesNothing(t *testing.T) {
	a := newApp(t)
	alice, bob := a.client(), a.client()
	alice.signup("alice")
	ub := bob.signup("bob")
	r := alice.post("/media/video_game/create", "title", "Home made", "description", "A game", "image", "https://img.test/a.png", "genres", "Puzzle, Cozy", "platforms", "PC")
	game := strings.TrimPrefix(r.Location, "/item/")
	alice.post("/item/"+game+"/seen", "state", "completed", "platform", "PC", "completion", "extra", "hours", "4.5")
	show := alice.open("show", "s1")
	for _, ep := range []string{"1", "2", "3"} { // in one evening
		alice.post("/item/"+show+"/seen", "state", "completed", "season", "1", "episode", ep, "finished_on", "2026-01-02")
	}
	film := alice.open("movie", "f1")
	for range 2 {
		alice.post("/item/"+film+"/seen", "state", "completed", "finished_on", "2026-01-03")
	}
	alice.post("/collections", "name", "Fantasy", "description", "Dragons")
	var col string
	a.st.DB.QueryRow(`SELECT id FROM collection WHERE name = 'Fantasy'`).Scan(&col)
	alice.post("/review", "entity_lot", "collection", "entity_id", col, "rating", "4", "text", "a good list")
	file := []byte(alice.get("/settings/export").Body)

	if err := a.st.ForgetMetadata(t.Context(), alice.me().ID, game); err != nil { // as on another server
		t.Fatal(err)
	}
	for range 2 {
		bob.importFile("generic_json", "export.json", file)
		if errs := waitImports(t, a, ub.ID); errs[0] != "" {
			t.Fatalf("import error: %v", errs)
		}
	}
	for q, want := range map[string]int{
		`SELECT count(*) FROM seen s JOIN metadata m ON m.id = s.metadata_id WHERE s.user_id = ? AND m.lot = 'show'`:                                       3,
		`SELECT count(*) FROM seen s JOIN metadata m ON m.id = s.metadata_id WHERE s.user_id = ? AND m.lot = 'movie'`:                                      2,
		`SELECT count(*) FROM seen WHERE user_id = ? AND extra->>'platform' = 'PC' AND extra->>'completion' = 'extra' AND manual_time_spent_minutes = 270`: 1,
		`SELECT count(*) FROM metadata WHERE created_by_user_id = ? AND title = 'Home made' AND description = 'A game' AND images LIKE '%a.png%' AND specifics LIKE '%PC%'
			AND (SELECT count(*) FROM metadata_to_genre g WHERE g.metadata_id = metadata.id) = 2`: 1,
		`SELECT count(*) FROM collection WHERE user_id = ? AND name = 'Fantasy' AND description = 'Dragons'`:   1,
		`SELECT count(*) FROM review WHERE user_id = ? AND entity_lot = 'collection' AND text = 'a good list'`: 1,
	} {
		var n int
		if err := a.st.DB.QueryRow(q, ub.ID).Scan(&n); err != nil || n != want {
			t.Errorf("%s\n%d (want %d) %v", q, n, want, err)
		}
	}
}

// TR-11: testdata/ryot.json is what scripts/ryot-export.sql got from a real Ryot
// 10.6.0. Everything in it arrives, with the states and times Ryot shows.
func TestImportFromRyot(t *testing.T) {
	a := newApp(t)
	c := a.client()
	u := c.signup("taro")
	file, err := os.ReadFile("testdata/ryot.json")
	if err != nil {
		t.Fatal(err)
	}
	for range 2 {
		c.importFile("generic_json", "ryot.json", file)
		if errs := waitImports(t, a, u.ID); errs[0] != "" {
			t.Fatalf("import error: %v", errs)
		}
	}
	latest := `SELECT count(*) FROM metadata m WHERE m.title = '%s' AND '%s' = (SELECT state FROM seen WHERE user_id = ? AND metadata_id = m.id ORDER BY last_updated_on DESC LIMIT 1)`
	for q, want := range map[string]int{
		`SELECT count(*) FROM seen WHERE user_id = ?`:                                    9,
		`SELECT count(*) FROM seen WHERE user_id = ? AND manual_time_spent_minutes = 90`: 1, // 5400 seconds
		`SELECT count(*) FROM review WHERE user_id = ?`:                                  5,
		`SELECT count(*) FROM review WHERE user_id = ? AND entity_lot = 'collection'`:    1,
		`SELECT count(*) FROM metadata WHERE created_by_user_id = ?`:                     5,
		`SELECT count(*) FROM metadata WHERE created_by_user_id = ? AND description LIKE '一行目%' AND images LIKE '%cover.jpg%'
			AND specifics LIKE '%Switch%' AND specifics LIKE '%"normally":120%'`: 1,
		`SELECT count(*) FROM metadata WHERE created_by_user_id = ? AND specifics LIKE '%第二話%'`:                                         1,
		`SELECT count(*) FROM metadata WHERE created_by_user_id = ? AND specifics LIKE '%24.5%'`:                                        1,
		`SELECT count(*) FROM collection_entity e JOIN collection c ON c.id = e.collection_id WHERE c.user_id = ? AND c.name = 'お気に入り'`: 1,
		fmt.Sprintf(latest, "同人誌", "in_progress"):                                                                                       1, // finished once, being read again
		fmt.Sprintf(latest, "手作り漫画", "on_a_hold"):                                                                                       1,
	} {
		var n int
		if err := a.st.DB.QueryRow(q, u.ID).Scan(&n); err != nil || n != want {
			t.Errorf("%s\n%d (want %d) %v", q, n, want, err)
		}
	}
}

// TR-12: workouts, templates, measurements and exercises go to the plugin that
// declares them, which is on afterwards, and come out again as they went in.
func TestRecordsOfPlugins(t *testing.T) {
	a, _ := pluginApp(t)
	alice, bob := a.client(), a.client()
	ua, ub := alice.signup("alice"), bob.signup("bob")
	file, err := os.ReadFile("testdata/ryot.json")
	if err != nil {
		t.Fatal(err)
	}
	// without the plugin the records are not lost in silence
	const left = "Left out, the plugin is not installed: "
	alice.importFile("generic_json", "ryot.json", file)
	if errs := waitImports(t, a, ua.ID); errs[0] != "" {
		t.Fatalf("import error: %v", errs)
	}
	mustContain(t, alice.get("/settings/imports").Body, left+"exercises, measurements, workout_templates, workouts")
	if r := alice.upload(zipOf(t, zipped{name: "main.js", body: "export default () => {}"}, zipped{name: "plugin.json", body: `{"id":"fitness","name":"Fitness","version":"1","api":1,
		"records":[{"name":"workouts","key":"details.id"},{"name":"workout_templates","key":"details.id"},{"name":"measurements","key":"timestamp"},{"name":"exercises","key":"id"}]}`})); r.Code != 303 {
		t.Fatalf("install = %d %s", r.Code, r.Body)
	}
	if alice.me().Preferences.PluginOn("fitness") {
		t.Fatal("on before there is anything")
	}
	alice.importFile("generic_json", "ryot.json", file)
	alice.importFile("generic_json", "ryot.json", file)
	if errs := waitImports(t, a, ua.ID); errs[0] != "" {
		t.Fatalf("import error: %v", errs)
	}
	if !alice.me().Preferences.PluginOn("fitness") {
		t.Error("the plugin is off")
	}
	out := []byte(alice.get("/settings/export").Body)
	// what Ryot refuses a whole file for: a list that is null, a field type of another name
	mustNotContain(t, string(out), "null")
	var ours, theirs struct {
		Collections []struct {
			Name                string
			InformationTemplate []struct{ Name, Lot string } `json:"information_template"`
		}
	}
	json.Unmarshal(out, &ours)
	json.Unmarshal(file, &theirs)
	types := map[string]string{}
	for _, c := range theirs.Collections {
		for _, f := range c.InformationTemplate {
			types[c.Name+"/"+f.Name] = f.Lot
		}
	}
	checked := 0
	for _, c := range ours.Collections {
		for _, f := range c.InformationTemplate {
			if want, ok := types[c.Name+"/"+f.Name]; ok {
				if checked++; f.Lot != want {
					t.Errorf("%s/%s is a %q, want %q", c.Name, f.Name, f.Lot, want)
				}
			}
		}
	}
	if checked == 0 {
		t.Error("no field of a list was compared")
	}
	bob.importFile("generic_json", "ikki.json", out)
	if errs := waitImports(t, a, ub.ID); errs[0] != "" {
		t.Fatalf("import error: %v", errs)
	}
	lists := func(b []byte) map[string][]any {
		var all map[string]json.RawMessage
		if err := json.Unmarshal(b, &all); err != nil {
			t.Fatal(err)
		}
		l := map[string][]any{}
		for _, name := range []string{"workouts", "workout_templates", "measurements", "exercises"} {
			var x []any
			json.Unmarshal(all[name], &x)
			slices.SortFunc(x, func(a, b any) int { return strings.Compare(fmt.Sprint(a), fmt.Sprint(b)) })
			l[name] = x
		}
		return l
	}
	want := lists(file)
	for who, got := range map[string]map[string][]any{"alice": lists(out), "bob": lists([]byte(bob.get("/settings/export").Body))} {
		for name := range want {
			if len(want[name]) == 0 || !reflect.DeepEqual(got[name], want[name]) {
				t.Errorf("%s: %s: %d entries, want the %d of the file", who, name, len(got[name]), len(want[name]))
			}
		}
	}
	// a file without them, and entries nobody can store
	alice.importFile("generic_json", "x.json", []byte(`{"workouts": [{"details": {}}, 5], "other": [{"id": 1}], "measurements": "none"}`))
	if errs := waitImports(t, a, ua.ID); errs[0] != "" {
		t.Errorf("import error: %v", errs)
	}
	page := alice.get("/settings/imports").Body
	mustContain(t, page, "workouts: a record has no details.id")
	mustContain(t, page, left+"other")
}

// TR-4, TR-5: bad files are reported; a second import waits; no import keeps running.
func TestBadImports(t *testing.T) {
	a := newApp(t)
	c := a.client()
	u := c.signup("alice")
	for _, body := range []string{`{"metadata": [`, `not json`, `{"metadata":[{"lot":"anime","identifier":"1","source":"anilist","seen_history":[{"progress":"abc"}]}]}`} {
		c.importFile("generic_json", "x.json", []byte(body))
		errs := waitImports(t, a, u.ID)
		if errs[0] == "" {
			t.Errorf("%q: no error reported", body)
		}
	}
	// a CSV importer on a binary file: reported, server alive
	c.importFile("goodreads", "x.csv", []byte{0, 1, 2, 0xff, '\n', '"', '"', '"'})
	waitImports(t, a, u.ID)
	if c.get("/").Code != 200 {
		t.Fatal("server broken after bad import")
	}
	// busy: a second import while one runs is refused; panics become failures
	release := make(chan struct{})
	a.srv.Imports.Register(slowConverter{release}, panicConverter{})
	c.post("/settings/imports", "source", "slow")
	if !a.srv.Imports.Running(u.ID) {
		t.Fatal("slow import not running")
	}
	c.post("/settings/imports", "source", "panics")
	close(release)
	waitImports(t, a, u.ID)
	rs, _ := a.srv.Imports.Reports(context.Background(), u.ID)
	for _, r := range rs {
		if r.Source == "panics" {
			t.Fatal("a second import started while one was running")
		}
	}
	c.post("/settings/imports", "source", "panics")
	if errs := waitImports(t, a, u.ID); !strings.Contains(errs[0], "could not read") {
		t.Fatalf("panic report = %q", errs[0])
	}
	if c.get("/").Code != 200 {
		t.Fatal("server down after a panicking importer")
	}
}

type slowConverter struct{ release chan struct{} }

func (slowConverter) Name() string             { return "slow" }
func (slowConverter) Fields() []transfer.Field { return nil }
func (s slowConverter) Convert(ctx context.Context, _ map[string]string, _ io.Reader) (transfer.CompleteExport, error) {
	<-s.release
	return transfer.CompleteExport{}, nil
}

type panicConverter struct{}

func (panicConverter) Name() string             { return "panics" }
func (panicConverter) Fields() []transfer.Field { return nil }
func (panicConverter) Convert(context.Context, map[string]string, io.Reader) (transfer.CompleteExport, error) {
	var x []int
	_ = x[3]
	return transfer.CompleteExport{}, nil
}

// DB-1: migrations apply once.
func TestMigrationsOnce(t *testing.T) {
	path := filepath.Join(t.TempDir(), "m.db")
	ctx := context.Background()
	var counts [2]int
	for i := range counts {
		d, err := db.Open(ctx, path)
		if err != nil {
			t.Fatal(err)
		}
		d.QueryRow(`SELECT count(*) FROM schema_migration`).Scan(&counts[i])
		var fk int
		d.QueryRow(`PRAGMA foreign_keys`).Scan(&fk)
		var mode string
		d.QueryRow(`PRAGMA journal_mode`).Scan(&mode)
		if fk != 1 || mode != "wal" {
			t.Fatalf("foreign_keys %d, journal %s", fk, mode)
		}
		d.Close()
	}
	if counts[0] == 0 || counts[0] != counts[1] {
		t.Fatalf("migrations %v", counts)
	}
}

// DB-2: a backup taken while writing opens and holds the data.
func TestBackupWhileRunning(t *testing.T) {
	a := newApp(t)
	c := a.client()
	u := c.signup("alice")
	mid := c.open("anime", "1")
	c.post("/review", "entity_id", mid, "rating", "5", "text", "backed up")
	dir := t.TempDir()
	stop := make(chan struct{})
	done := make(chan struct{})
	go func() { // keep writing during the backup
		defer close(done)
		for i := 0; ; i++ {
			select {
			case <-stop:
				return
			default:
				a.st.TouchUserEntity(context.Background(), u.ID, "metadata", mid)
			}
		}
	}()
	out := filepath.Join(dir, "b.db")
	os.WriteFile(out, []byte("old backup"), 0o600)
	err := backupTo(context.Background(), a.st, "/nonexistent/ikki.db", out)
	close(stop)
	<-done
	if err != nil {
		t.Fatal(err)
	}
	d, err := db.Open(context.Background(), out)
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	var n int
	d.QueryRow(`SELECT count(*) FROM review WHERE text = 'backed up'`).Scan(&n)
	var ok string
	d.QueryRow(`PRAGMA integrity_check`).Scan(&ok)
	if n != 1 || ok != "ok" {
		t.Fatalf("backup: %d reviews, integrity %s", n, ok)
	}
	// never over the database itself
	live := filepath.Join(dir, "ikki.db")
	if backupTo(context.Background(), a.st, live, live) == nil || backupTo(context.Background(), a.st, live, live+"-wal") == nil {
		t.Fatal("backup over the database allowed")
	}
}

// DB-3: two people writing at once do not get "database is locked".
func TestConcurrentWrites(t *testing.T) {
	a := newApp(t)
	alice, bob := a.client(), a.client()
	ua := alice.signup("alice")
	ub := bob.signup("bob")
	mid := alice.open("anime", "1")
	var wg sync.WaitGroup
	errs := make(chan string, 200)
	for _, c := range []*client{alice, bob} {
		wg.Add(1)
		go func(c *client) {
			defer wg.Done()
			for i := 0; i < 40; i++ {
				if r := c.post("/item/"+mid+"/seen", "state", "in_progress", "episode", "1"); r.Code != http.StatusSeeOther {
					errs <- r.Body
				}
				if r := c.post("/review", "entity_id", mid, "rating", "4"); r.Code != http.StatusSeeOther {
					errs <- r.Body
				}
			}
		}(c)
	}
	wg.Wait()
	close(errs)
	for e := range errs {
		t.Fatalf("write failed: %.200s", e)
	}
	for _, u := range []*store.User{ua, ub} {
		var n int
		a.st.DB.QueryRow(`SELECT count(*) FROM seen WHERE user_id = ?`, u.ID).Scan(&n)
		if n != 40 {
			t.Fatalf("%s has %d history entries", u.Name, n)
		}
	}
}

// DB-4: the health check.
func TestHealth(t *testing.T) {
	a := newApp(t)
	if err := checkHealth(strings.TrimPrefix(a.ts.URL, "http://")); err != nil {
		t.Fatal(err)
	}
	if checkHealth("127.0.0.1:1") == nil {
		t.Fatal("dead server reported healthy")
	}
}
