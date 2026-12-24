package main

import (
	"context"
	"database/sql"
	_ "embed"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/rurutheGeek/ikki/internal/db"
)

//go:embed testdata/ikki-0.1.2.sql
var oldDatabase string

// writeOldDatabase puts a database made by ikki 0.1.2 at path.
func writeOldDatabase(t *testing.T, path string) {
	t.Helper()
	d, err := sql.Open("sqlite", "file:"+path)
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	if _, err := d.Exec(oldDatabase); err != nil {
		t.Fatal(err)
	}
	// Migration 0003 fills in the Japanese title of such works.
	if _, err := d.Exec(`UPDATE metadata SET source = 'anilist', identifier = '1', original_title = '見本のアニメ', original_language = 'ja'
		WHERE title = 'Example Anime'`); err != nil {
		t.Fatal(err)
	}
}

func count(t *testing.T, d *sql.DB, query string) (n int) {
	t.Helper()
	if err := d.QueryRow(query).Scan(&n); err != nil {
		t.Fatalf("%s: %v", query, err)
	}
	return n
}

// DB-5: a database of ikki 0.1.2 with records in it works in this version, and
// the copy made before the update is the database as it was.
func TestUpgradeFromOldVersion(t *testing.T) {
	path := filepath.Join(t.TempDir(), "ikki.db")
	writeOldDatabase(t, path)
	a := openApp(t, path)

	for query, want := range map[string]int{
		`SELECT count(*) FROM user`:                               2,
		`SELECT count(*) FROM metadata`:                           3,
		`SELECT count(*) FROM seen`:                               3,
		`SELECT count(*) FROM review`:                             3,
		`SELECT count(*) FROM metadata WHERE title_ja = '見本のアニメ'`: 1,
		// 0005: the game on hold leaves In Progress, the manga stays.
		`SELECT count(*) FROM collection_entity e JOIN collection c ON c.id = e.collection_id WHERE c.system_name = 'in_progress'`: 1,
		`SELECT count(*) FROM pragma_foreign_key_check`: 0,
	} {
		if n := count(t, a.st.DB, query); n != want {
			t.Errorf("%s = %d, want %d", query, n, want)
		}
	}

	// The old passwords, records and privacy still hold, and new ones can be added.
	alice, bob := a.client(), a.client()
	for c, form := range map[*client][]string{
		alice: {"name", "alice", "password", "old-password-a"},
		bob:   {"name", "bob", "password", "old-password-b"},
	} {
		if r := c.post("/auth/login", form...); r.Code != 303 || r.Location != "/" {
			t.Fatalf("login of %s: %d %s", form[1], r.Code, r.Location)
		}
	}
	var anime, manga string
	a.st.DB.QueryRow(`SELECT id FROM metadata WHERE title = 'Example Anime'`).Scan(&anime)
	a.st.DB.QueryRow(`SELECT id FROM metadata WHERE title = 'Example Manga'`).Scan(&manga)
	mustContain(t, alice.get("/item/"+anime).Body, "From bob")
	mustContain(t, alice.get("/item/"+manga).Body, "A private review")
	mustContain(t, bob.get("/item/"+anime).Body, "A public review")
	mustNotContain(t, bob.get("/item/"+manga).Body, "A private review")
	for _, page := range []string{"/", "/media/anime", "/statistics", "/collections", "/activity", "/settings"} {
		if r := alice.get(page); r.Code != 200 {
			t.Errorf("%s = %d", page, r.Code)
		}
	}
	if r := bob.post("/item/"+manga+"/seen", "state", "completed"); r.Code != 303 {
		t.Errorf("a new record = %d", r.Code)
	}

	old, err := sql.Open("sqlite", "file:"+filepath.Join(filepath.Dir(path), "ikki-before-0002.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer old.Close()
	if n := count(t, old, `SELECT count(*) FROM schema_migration`); n != 1 {
		t.Errorf("the copy has %d migrations", n)
	}
	if n := count(t, old, `SELECT count(*) FROM review`); n != 3 {
		t.Errorf("the copy has %d reviews", n)
	}
}

// SF-9: the only administrator gets back in after forgetting the password.
func TestResetPasswordCommand(t *testing.T) {
	a := newApp(t)
	c := a.client()
	c.signup("alice")
	t.Setenv("IKKI_DATA_DIR", dataDir(t, a))
	if err := userCmd([]string{"reset-password", "-name", "alice", "-password", "a-new-password"}); err != nil {
		t.Fatal(err)
	}
	if r := c.get("/settings"); r.Code == 200 {
		t.Error("the old session still works")
	}
	if r := a.client().post("/auth/login", "name", "alice", "password", "password-alice"); r.Code != 401 {
		t.Errorf("the old password = %d", r.Code)
	}
	if r := a.client().post("/auth/login", "name", "alice", "password", "a-new-password"); r.Code != 303 {
		t.Errorf("the new password = %d", r.Code)
	}
	for _, args := range [][]string{
		{"reset-password", "-name", "nobody", "-password", "a-new-password"},
		{"reset-password", "-name", "alice", "-password", "short"},
		{"reset-password", "-password", "a-new-password"},
		{"reset-protection"},
		{"unknown"},
		{},
	} {
		if userCmd(args) == nil {
			t.Errorf("user %s succeeded", strings.Join(args, " "))
		}
	}
	if err := userCmd([]string{"create", "-name", "carol", "-password", "password-carol", "-admin"}); err != nil {
		t.Fatal(err)
	}
	if u, err := a.st.UserByName(context.Background(), "carol"); err != nil || !u.IsAdmin() {
		t.Errorf("carol: %v", err)
	}
	if err := userCmd([]string{"reset-protection", "-name", "carol"}); err != nil {
		t.Error(err)
	}
}

// dataDir is the folder of the database a runs on.
func dataDir(t *testing.T, a *app) string {
	t.Helper()
	var file string
	if err := a.st.DB.QueryRow(`SELECT file FROM pragma_database_list WHERE name = 'main'`).Scan(&file); err != nil {
		t.Fatal(err)
	}
	return filepath.Dir(file)
}

// VR-1: the settings page names the running version.
func TestVersionShown(t *testing.T) {
	a := newApp(t)
	c := a.client()
	c.signup("alice")
	mustContain(t, c.get("/settings").Body, "ikki test</a>")
}

// DB-6: a new server makes no copy.
func TestNoCopyOfANewDatabase(t *testing.T) {
	dir := t.TempDir()
	for range 2 {
		d, err := db.Open(context.Background(), filepath.Join(dir, "ikki.db"))
		if err != nil {
			t.Fatal(err)
		}
		d.Close()
	}
	files, _ := os.ReadDir(dir)
	for _, f := range files {
		if strings.HasPrefix(f.Name(), "ikki-before-") {
			t.Errorf("%s was made", f.Name())
		}
	}
}
