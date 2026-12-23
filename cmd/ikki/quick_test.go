package main

import (
	"context"
	"html"
	"net/http"
	"regexp"
	"strings"
	"testing"
)

var undoRe = regexp.MustCompile(`data-undo="([^"]*)"`)

// QM-1..6: the quick menu of a card.
func TestQuickMenu(t *testing.T) {
	a := newApp(t)
	c := a.client()
	u := c.signup("alice")
	mid := c.open("anime", "1")
	path := "/item/" + mid + "/quick"
	count := func(q string, args ...any) (n int) {
		t.Helper()
		if err := a.st.DB.QueryRow(q, args...).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return
	}
	do := func(kind, value string) string {
		t.Helper()
		body := c.post(path, "do", kind, "value", value).Body
		m := undoRe.FindStringSubmatch(body)
		if m == nil {
			t.Fatalf("%s %s: %s", kind, value, body)
		}
		return html.UnescapeString(m[1])
	}
	undo := func(token string) {
		t.Helper()
		mustContain(t, c.post(path, "do", "undo", "token", token).Body, `data-message="Undone"`)
	}
	list := func(name string) (id string) {
		a.st.DB.QueryRow(`SELECT id FROM collection WHERE user_id = ? AND (system_name = ? OR name = ?)`, u.ID, name, name).Scan(&id)
		return
	}
	library := func() int {
		return count(`SELECT count(*) FROM user_to_entity WHERE user_id = ? AND entity_id = ?`, u.ID, mid)
	}

	// the menu offers the lists that do not repeat the state
	menu := c.get(path).Body
	for _, want := range []string{`data-value="` + list("owned"), `data-value="` + list("watchlist"), `data-do="rate" data-value="5"`, `data-value="dropped"`} {
		mustContain(t, menu, want)
	}
	mustNotContain(t, menu, list("completed"))
	if library() != 0 {
		t.Fatal("opening the menu recorded something")
	}

	// a rating on its own, taken back, leaves no trace
	token := do("rate", "4")
	if count(`SELECT rating FROM review WHERE user_id = ?`, u.ID) != 80 {
		t.Fatal("rating not saved")
	}
	mustContain(t, c.get("/media/anime").Body, `class="tr pill"`)
	undo(token)
	if count(`SELECT count(*) FROM review`) != 0 || library() != 0 {
		t.Fatal("undo left something")
	}

	// changing the rating keeps the review's text; choosing it again clears it
	c.post("/review", "entity_id", mid, "rating", "3", "text", "good", "visibility", "private")
	token = do("rate", "5")
	if count(`SELECT count(*) FROM review WHERE rating = 100 AND text = 'good' AND visibility = 'private'`) != 1 {
		t.Fatal("review changed beyond its rating")
	}
	undo(token)
	if count(`SELECT count(*) FROM review WHERE rating = 60`) != 1 {
		t.Fatal("old rating not restored")
	}
	do("rate", "3")
	if count(`SELECT count(*) FROM review WHERE rating IS NULL AND text = 'good'`) != 1 {
		t.Fatal("rating not cleared, or text lost")
	}

	// states: one open entry moves along, a finished work starts a new one
	do("list", list("watchlist"))
	token = do("state", "in_progress")
	if count(`SELECT count(*) FROM seen`) != 1 || count(`SELECT count(*) FROM collection_entity WHERE collection_id = ?`, list("watchlist")) != 0 {
		t.Fatal("start not recorded")
	}
	undo(token)
	if count(`SELECT count(*) FROM seen`) != 0 || count(`SELECT count(*) FROM collection_entity WHERE collection_id = ?`, list("watchlist")) != 1 {
		t.Fatal("undo did not restore the watchlist")
	}
	do("state", "in_progress")
	token = do("state", "completed")
	if count(`SELECT count(*) FROM seen`) != 1 || count(`SELECT count(*) FROM seen WHERE state = 'completed'`) != 1 {
		t.Fatal("open entry not finished")
	}
	undo(token)
	if count(`SELECT count(*) FROM seen WHERE state = 'in_progress' AND finished_on IS NULL`) != 1 {
		t.Fatal("undo did not reopen")
	}
	do("state", "completed")
	c.post(path, "do", "state", "value", "completed")
	do("state", "in_progress")
	if count(`SELECT count(*) FROM seen`) != 2 {
		t.Fatal("finished entry must stay when started again")
	}

	// taking a work off a list and back keeps what was noted there
	do("list", list("owned"))
	a.st.DB.Exec(`UPDATE collection_entity SET information = '{"Note":"Switch 500h"}' WHERE collection_id = ?`, list("owned"))
	token = do("list", list("owned"))
	undo(token)
	if count(`SELECT count(*) FROM collection_entity WHERE information LIKE '%Switch 500h%'`) != 1 {
		t.Fatal("note lost")
	}
	// an undo works once
	if res := c.post(path, "do", "undo", "token", token); strings.Contains(res.Body, "data-undo") {
		t.Fatal("undone twice")
	}

	// somebody else's list cannot be changed
	bob := a.client()
	bob.signup("bob")
	before := count(`SELECT count(*) FROM collection_entity`)
	bob.post(path, "do", "list", "value", list("owned"))
	if count(`SELECT count(*) FROM collection_entity`) != before {
		t.Fatal("bob changed alice's list")
	}
}

// QM-7: the menu of a search result stores nothing until something is chosen.
func TestQuickMenuOnNewSearchResult(t *testing.T) {
	a := newApp(t)
	c := a.client()
	c.signup("alice")
	page := c.get("/media/anime/search?q=Frieren").Body
	mustContain(t, page, `data-item=""`)
	mustContain(t, page, "data-quick")
	stored := func() (n int) {
		a.st.DB.QueryRowContext(context.Background(), `SELECT COUNT(*) FROM metadata`).Scan(&n)
		return
	}

	path := "/open/quick?lot=anime&source=anilist&identifier=1&title=Frieren"
	menu := c.get(path)
	mustContain(t, menu.Body, `data-do="state"`)
	mustContain(t, menu.Body, `data-item=""`)
	for _, do := range []string{"undo", "", "delete"} {
		if r := c.post(path, "do", do); r.Code != http.StatusBadRequest {
			t.Fatalf("do=%q: %d", do, r.Code)
		}
	}
	if r := a.client().post(path, "do", "state", "value", "completed"); r.Code == http.StatusOK {
		t.Fatal("recorded without signing in")
	}
	if n := stored(); n != 0 {
		t.Fatalf("%d works stored by opening the menu", n)
	}

	r := c.post(path, "do", "state", "value", "completed")
	if r.Code != http.StatusOK || stored() != 1 {
		t.Fatalf("choose = %d, %d stored", r.Code, stored())
	}
	id := regexpFind(r.Body, `data-item="met_[A-Za-z0-9]+"`)
	id = strings.TrimSuffix(strings.TrimPrefix(id, `data-item="`), `"`)
	m, err := a.st.Metadata(context.Background(), id)
	if err != nil || m.IsPartial {
		t.Fatalf("details not fetched: %q %v", id, err)
	}
	mustContain(t, c.get("/media/anime").Body, "Frieren")
	mustContain(t, c.get("/media/anime/search?q=Frieren").Body, `data-item="`+id+`"`)
	if r := c.get("/open/quick?lot=anime&source=nope&identifier=1"); r.Code != http.StatusBadRequest {
		t.Fatalf("unknown source = %d", r.Code)
	}
}
