package main

import (
	"context"
	"net/http"
	"strings"
	"testing"
)

type seenRow struct {
	ID, State, Extra string
	Progress         float64
}

func seens(t *testing.T, a *app, userID, mid string) []seenRow {
	t.Helper()
	rows, err := a.st.DB.Query(`SELECT id, state, extra, progress FROM seen WHERE user_id = ? AND metadata_id = ? ORDER BY created_on, id`, userID, mid)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var out []seenRow
	for rows.Next() {
		var r seenRow
		rows.Scan(&r.ID, &r.State, &r.Extra, &r.Progress)
		out = append(out, r)
	}
	return out
}

// inLists returns the system lists a work is in for a user.
func inLists(t *testing.T, a *app, userID, mid string) string {
	t.Helper()
	rows, _ := a.st.DB.Query(`SELECT c.system_name FROM collection_entity e JOIN collection c ON c.id = e.collection_id
		WHERE c.user_id = ? AND e.entity_id = ? AND c.system_name IS NOT NULL ORDER BY c.system_name`, userID, mid)
	defer rows.Close()
	var out []string
	for rows.Next() {
		var n string
		rows.Scan(&n)
		out = append(out, n)
	}
	return strings.Join(out, ",")
}

// RE-2: the default lists follow the history.
func TestListsFollowHistory(t *testing.T) {
	a := newApp(t)
	c := a.client()
	u := c.signup("alice")
	mid := c.open("anime", "1")
	var watchlist string
	a.st.DB.QueryRow(`SELECT id FROM collection WHERE user_id = ? AND system_name = 'watchlist'`, u.ID).Scan(&watchlist)
	c.post("/collections/"+watchlist+"/add", "entity_id", mid)
	if got := inLists(t, a, u.ID, mid); got != "watchlist" {
		t.Fatalf("after adding to watchlist: %s", got)
	}
	c.post("/item/"+mid+"/seen", "state", "in_progress", "episode", "7")
	if got := inLists(t, a, u.ID, mid); got != "in_progress" {
		t.Fatalf("after starting: %s", got)
	}
	s := seens(t, a, u.ID, mid)
	if len(s) != 1 || s[0].Progress != 25 {
		t.Fatalf("7 of 28 episodes = %+v", s)
	}
	c.post("/seen/"+s[0].ID, "state", "completed")
	if got := inLists(t, a, u.ID, mid); got != "completed" {
		t.Fatalf("after finishing: %s", got)
	}
	c.post("/seen/" + s[0].ID + "/delete")
	if got := inLists(t, a, u.ID, mid); got != "" {
		t.Fatalf("after deleting the history: %s", got)
	}
}

// RE-3: progress for each kind of work.
func TestProgressByKind(t *testing.T) {
	a := newApp(t)
	c := a.client()
	u := c.signup("alice")
	cases := []struct {
		lot, id string
		form    []string
		want    float64
	}{
		{"anime", "1", []string{"episode", "14"}, 50},
		{"manga", "m1", []string{"chapter", "50"}, 25},
		{"manga", "m1", []string{"volume", "27"}, 100},
		{"manga", "m2", []string{"chapter", "12.5"}, 0}, // total unknown: no percentage
		{"show", "s1", []string{"season", "1", "episode", "9"}, 47.4},
		{"show", "s1", []string{"season", "2", "episode", "10"}, 100}, // specials do not count
		{"podcast", "p1", []string{"podcast_episode", "100"}, 25},
		{"anime", "2", []string{"episode", "NaN", "progress", "NaN"}, 0},
		{"manga", "m1", []string{"chapter", "Inf"}, 0},
	}
	for _, tc := range cases {
		mid := c.open(tc.lot, tc.id)
		a.st.DB.Exec(`DELETE FROM seen WHERE metadata_id = ?`, mid)
		r := c.post("/item/"+mid+"/seen", append([]string{"state", "in_progress"}, tc.form...)...)
		if r.Code != http.StatusSeeOther {
			t.Fatalf("%s %v: %d", tc.id, tc.form, r.Code)
		}
		s := seens(t, a, u.ID, mid)
		if len(s) != 1 || s[0].Progress != tc.want {
			t.Errorf("%s %v: progress %+v, want %v", tc.id, tc.form, s, tc.want)
		}
		if p := c.get("/item/" + mid); p.Code != 200 {
			t.Errorf("%s page after record = %d", tc.id, p.Code)
		}
	}
	// the manga with unknown totals shows the chapter it is at
	mustContain(t, c.get("/item/"+c.open("manga", "m2")).Body, "12.5")
}

// RE-4, RE-5: reviews, comments and likes.
func TestReviewsAndComments(t *testing.T) {
	a := newApp(t)
	alice, bob := a.client(), a.client()
	ua := alice.signup("alice")
	ub := bob.signup("bob")
	mid := alice.open("anime", "1")
	alice.post("/review", "entity_id", mid, "rating", "4") // rating only
	var n int
	a.st.DB.QueryRow(`SELECT count(*) FROM review WHERE user_id = ? AND rating = 80 AND text IS NULL OR text = ''`, ua.ID).Scan(&n)
	if n != 1 {
		t.Fatal("rating-only review not saved as 80")
	}
	rid := ""
	a.st.DB.QueryRow(`SELECT id FROM review WHERE user_id = ?`, ua.ID).Scan(&rid)
	alice.post("/review", "id", rid, "entity_id", mid, "rating", "", "text", "edited") // text only, same review
	a.st.DB.QueryRow(`SELECT count(*) FROM review WHERE user_id = ?`, ua.ID).Scan(&n)
	if n != 1 {
		t.Fatalf("editing made %d reviews", n)
	}
	alice.post("/review", "entity_id", mid) // nothing: refused
	a.st.DB.QueryRow(`SELECT count(*) FROM review`).Scan(&n)
	if n != 1 {
		t.Fatal("empty review saved")
	}
	bob.post("/review", "entity_id", mid, "rating", "2", "text", "not for me")
	page := alice.get("/item/" + mid).Body
	mustContain(t, page, "edited")
	mustContain(t, page, "not for me")

	bob.post("/review/"+rid+"/comment", "text", "why?")
	var cid string
	a.st.DB.QueryRow(`SELECT id FROM review_comment WHERE user_id = ?`, ub.ID).Scan(&cid)
	likes := func() int {
		var n int
		a.st.DB.QueryRow(`SELECT count(*) FROM review_comment_like WHERE comment_id = ?`, cid).Scan(&n)
		return n
	}
	alice.post("/comment/" + cid + "/like")
	if likes() != 1 {
		t.Fatal("like not saved")
	}
	alice.post("/comment/" + cid + "/like")
	if likes() != 0 {
		t.Fatal("second press did not take the like back")
	}
	alice.post("/comment/" + cid + "/like")
	alice.post("/comment/" + cid + "/delete") // not hers
	a.st.DB.QueryRow(`SELECT count(*) FROM review_comment`).Scan(&n)
	if n != 1 {
		t.Fatal("deleted someone else's comment")
	}
	alice.post("/review/" + rid + "/delete")
	for _, q := range []string{`SELECT count(*) FROM review WHERE id = '` + rid + `'`, `SELECT count(*) FROM review_comment`, `SELECT count(*) FROM review_comment_like`} {
		a.st.DB.QueryRow(q).Scan(&n)
		if n != 0 {
			t.Fatalf("left after deleting the review: %s = %d", q, n)
		}
	}
}

// RE-6: deleting a user leaves nothing of theirs.
func TestDeleteUserCascades(t *testing.T) {
	a := newApp(t)
	admin, bob := a.client(), a.client()
	admin.signup("alice")
	ub := bob.signup("bob")
	mid := bob.open("anime", "1")
	bob.post("/item/"+mid+"/seen", "state", "completed")
	bob.post("/review", "entity_id", mid, "rating", "5", "text", "x")
	bob.post("/collections", "name", "Bob's")
	bob.post("/settings/sharing", "action", "create_token", "name", "t")
	bob.post("/settings/sharing", "action", "create_link", "name", "l")
	bob.post("/settings/integrations", "action", "create", "provider", "generic_json_sink")
	bob.post("/settings/notifications", "action", "add", "lot", "ntfy", "ntfy_topic", "b")
	if r := admin.post("/settings/users/"+ub.ID, "action", "delete"); r.Code != http.StatusSeeOther {
		t.Fatalf("delete user = %d", r.Code)
	}
	rows, _ := a.st.DB.Query(`SELECT m.name FROM sqlite_master m WHERE m.type = 'table'`)
	var tables []string
	for rows.Next() {
		var n string
		rows.Scan(&n)
		tables = append(tables, n)
	}
	rows.Close()
	for _, tb := range tables {
		var has int
		a.st.DB.QueryRow(`SELECT count(*) FROM pragma_table_info(?) WHERE name = 'user_id'`, tb).Scan(&has)
		if has == 0 {
			continue
		}
		var n int
		a.st.DB.QueryRow(`SELECT count(*) FROM "`+tb+`" WHERE user_id = ?`, ub.ID).Scan(&n)
		if n != 0 {
			t.Errorf("%s keeps %d rows of the deleted user", tb, n)
		}
	}
	var fk int
	a.st.DB.QueryRow(`SELECT count(*) FROM pragma_foreign_key_check`).Scan(&fk)
	if fk != 0 {
		t.Errorf("%d broken foreign keys", fk)
	}
	if admin.get("/item/"+mid).Code != 200 || admin.get("/compare").Code != 200 {
		t.Error("pages break after deleting a user")
	}
}

// RE-7: works made by hand.
func TestCustomWork(t *testing.T) {
	a := newApp(t)
	c := a.client()
	u := c.signup("alice")
	r := c.post("/media/manga/create", "title", "Doujinshi", "chapters", "3", "genres", "Comedy")
	if r.Code != http.StatusSeeOther || !strings.HasPrefix(r.Location, "/item/") {
		t.Fatalf("create = %d %s", r.Code, r.Location)
	}
	mid := strings.TrimPrefix(r.Location, "/item/")
	c.post("/item/"+mid+"/seen", "state", "in_progress", "chapter", "1")
	if s := seens(t, a, u.ID, mid); len(s) != 1 || s[0].Progress != 33.3 {
		t.Fatalf("custom work progress = %+v", s)
	}
	mustContain(t, c.get("/item/"+mid).Body, "Doujinshi")
	if r := c.post("/item/" + mid + "/refresh"); r.Code != http.StatusSeeOther {
		t.Fatalf("refreshing a custom work = %d", r.Code)
	}
	mustContain(t, c.get("/item/"+mid).Body, "Doujinshi")
}

// RE-8: fetching details again keeps the records.
func TestRefreshKeepsRecords(t *testing.T) {
	a := newApp(t)
	c := a.client()
	u := c.signup("alice")
	mid := c.open("anime", "1")
	c.post("/item/"+mid+"/seen", "state", "in_progress", "episode", "3")
	c.post("/review", "entity_id", mid, "rating", "5", "text", "keep me")
	a.st.DB.Exec(`UPDATE metadata SET last_updated_on = '2000-01-01T00:00:00.000Z', title = 'Old title' WHERE id = ?`, mid)
	page := c.get("/item/" + mid).Body // stale: fetched again on view
	mustContain(t, page, "Frieren")
	mustContain(t, page, "keep me")
	c.post("/item/" + mid + "/refresh")
	if s := seens(t, a, u.ID, mid); len(s) != 1 {
		t.Fatalf("records after refresh = %+v", s)
	}
	m, _ := a.st.Metadata(context.Background(), mid)
	if m.Title != "Frieren" || m.Specifics.Episodes != 28 {
		t.Fatalf("details not refreshed: %+v", m)
	}
}
