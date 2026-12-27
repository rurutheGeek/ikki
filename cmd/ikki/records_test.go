package main

import (
	"context"
	"github.com/rurutheGeek/ikki/internal/store"
	"html/template"
	"net/http"
	"net/url"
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
	mustContain(t, bob.get("/activity").Body, "why?")
	mustContain(t, bob.get("/").Body, `/item/`+mid+`#review-`+rid+`" title=`) // how many there are, with the way to them
	reply := `action="/review/` + rid + `/comment"`
	mustContain(t, bob.get("/activity").Body, reply)
	mustNotContain(t, bob.get("/").Body, reply) // the first page is for reading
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
	a.turnOn("ntfy")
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

// RE-9: a work can be taken out of one's own library; other people's records stay.
func TestForgetWork(t *testing.T) {
	a := newApp(t)
	alice, bob := a.client(), a.client()
	ua := alice.signup("alice")
	ub := bob.signup("bob")
	al, bo := newAPI(t, a, alice), newAPI(t, a, bob)
	count := func(q string, args ...any) int {
		t.Helper()
		var n int
		if err := a.st.DB.QueryRow(q, args...).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	left := func(uid, mid string) int {
		return count(`SELECT (SELECT count(*) FROM seen WHERE user_id = ?1 AND metadata_id = ?2)
			+ (SELECT count(*) FROM review WHERE user_id = ?1 AND entity_id = ?2)
			+ (SELECT count(*) FROM user_to_entity WHERE user_id = ?1 AND entity_id = ?2)
			+ (SELECT count(*) FROM collection_entity e JOIN collection c ON c.id = e.collection_id WHERE c.user_id = ?1 AND e.entity_id = ?2)`, uid, mid)
	}
	record := func(x *api, mid string) {
		t.Helper()
		x.must("POST", "/items/"+mid+"/seen", obj{"state": "completed"}, nil, 200)
		x.must("POST", "/reviews", obj{"entity_lot": "metadata", "entity_id": mid, "rating": 80, "text": "good"}, nil, 200)
	}

	// a work from a source, recorded by both
	mid := alice.open("anime", "1")
	if strings.Contains(alice.get("/item/"+mid).Body, "/item/"+mid+"/delete") {
		t.Fatal("delete is offered for a work that is not in the library")
	}
	record(al, mid)
	record(bo, mid)
	bobs := left(ub.ID, mid)
	if !strings.Contains(alice.get("/item/"+mid).Body, "/item/"+mid+"/delete") {
		t.Fatal("no delete button")
	}
	if r := alice.post("/item/" + mid + "/delete"); r.Code != http.StatusSeeOther || r.Location != "/media/anime" {
		t.Fatalf("delete = %d %s", r.Code, r.Location)
	}
	if n := left(ua.ID, mid); n != 0 {
		t.Fatalf("%d records of alice left", n)
	}
	if n := left(ub.ID, mid); n != bobs || bobs < 4 {
		t.Fatalf("bob had %d records, now %d", bobs, n)
	}
	if count(`SELECT count(*) FROM metadata WHERE id = ?`, mid) != 1 {
		t.Fatal("the work of a source was deleted")
	}
	al.must("DELETE", "/items/"+mid, nil, nil, 404) // already gone

	// a work made by hand goes away with its last record
	custom := func() string {
		var it struct{ ID string }
		al.must("POST", "/items/custom", obj{"lot": "video_game", "title": "Tool"}, &it, 201)
		return it.ID
	}
	own := custom()
	al.must("DELETE", "/items/"+own, nil, nil, 204)
	if count(`SELECT count(*) FROM metadata WHERE id = ?`, own) != 0 {
		t.Fatal("the hand-made work stayed")
	}
	shared := custom()
	record(bo, shared)
	al.must("DELETE", "/items/"+shared, nil, nil, 204)
	if count(`SELECT count(*) FROM metadata WHERE id = ?`, shared) != 1 || left(ub.ID, shared) < 4 {
		t.Fatal("bob lost his records of alice's work")
	}
	// bob did not make it, so it stays when he lets go too
	bo.must("DELETE", "/items/"+shared, nil, nil, 204)
	if count(`SELECT count(*) FROM metadata WHERE id = ?`, shared) != 1 {
		t.Fatal("bob deleted a work he did not make")
	}
}

// RE-10: the media list shows the lists a work is in, but nobody else's.
func TestListTags(t *testing.T) {
	a := newApp(t)
	alice, bob := a.client(), a.client()
	alice.signup("alice")
	bob.signup("bob")
	al, bo := newAPI(t, a, alice), newAPI(t, a, bob)
	mid := alice.open("anime", "1")
	add := func(x *api, name string) {
		t.Helper()
		var cs []struct{ ID, Name string }
		x.must("GET", "/collections", nil, &cs, 200)
		for _, c := range cs {
			if c.Name == name {
				x.must("POST", "/collections/"+c.ID+"/items", obj{"entity_lot": "metadata", "entity_id": mid}, nil, 200)
				return
			}
		}
		t.Fatalf("no list %s", name)
	}
	al.must("POST", "/collections", obj{"name": "Played before"}, nil, 201)
	bo.must("POST", "/collections", obj{"name": "Secret of bob"}, nil, 201)
	add(al, "Owned")
	add(al, "Played before")
	add(bo, "Secret of bob")
	al.must("POST", "/items/"+mid+"/seen", obj{"state": "completed"}, nil, 200)
	page := alice.get("/media/anime").Body
	for _, want := range []string{`<span class="pill state">Completed</span>`, `<span class="pill">Owned</span>`, `<span class="pill">Played before</span>`} {
		if strings.Count(page, want) != 1 {
			t.Errorf("%d times %s", strings.Count(page, want), want)
		}
	}
	mustNotContain(t, page, "Secret of bob")
	mustNotContain(t, page, `<span class="pill">Completed</span>`) // the state already says so
	var l struct {
		Items []struct{ Collections []struct{ Name string } }
	}
	al.must("GET", "/media?lot=anime", nil, &l, 200)
	if len(l.Items) != 1 || len(l.Items[0].Collections) != 2 {
		t.Fatalf("api = %+v", l)
	}
}

// RE-11: time spent is entered as hours and minutes and kept in minutes.
func TestTimeSpentInput(t *testing.T) {
	a := newApp(t)
	c := a.client()
	u := c.signup("alice")
	mid := c.open("anime", "1")
	c.post("/item/"+mid+"/seen", "state", "in_progress", "hours", "12", "minutes", "30")
	var n int
	a.st.DB.QueryRow(`SELECT manual_time_spent_minutes FROM seen WHERE user_id = ? AND metadata_id = ?`, u.ID, mid).Scan(&n)
	if n != 750 {
		t.Fatalf("minutes = %d, want 750", n)
	}
	page := c.get("/item/" + mid).Body
	mustContain(t, page, `value="12"><span>`)
	mustContain(t, page, `name="minutes" min="0" value="30"`)
}

// RE-12: the list sorts by the user's total time, and the list filter offers
// only lists that narrow anything down.
func TestSortByTimeSpent(t *testing.T) {
	a := newApp(t)
	c := a.client()
	c.signup("alice")
	x := newAPI(t, a, c)
	short, long, none := c.open("anime", "1"), c.open("anime", "5"), c.open("anime", "6")
	x.must("POST", "/items/"+short+"/seen", obj{"state": "completed", "manual_time_spent_minutes": 100}, nil, 200)
	x.must("POST", "/items/"+long+"/seen", obj{"state": "completed", "manual_time_spent_minutes": 60}, nil, 200)
	x.must("POST", "/items/"+long+"/seen", obj{"state": "completed", "manual_time_spent_minutes": 60}, nil, 200)
	x.must("POST", "/items/"+none+"/seen", obj{"state": "completed"}, nil, 200)
	var l struct {
		Items []struct{ Item struct{ ID string } }
	}
	x.must("GET", "/media?lot=anime&sort=time_spent", nil, &l, 200)
	if len(l.Items) != 3 || l.Items[0].Item.ID != long || l.Items[1].Item.ID != short || l.Items[2].Item.ID != none {
		t.Fatalf("order = %+v", l.Items)
	}
	page := c.get("/media/anime?sort=time_spent").Body
	mustContain(t, page, `value="time_spent" selected`)
	mustNotContain(t, page, `>Owned</option>`)
}

// RE-13: Japanese readers see the Japanese title and can search either name.
// Others, and the export, keep the source's title.
func TestJapaneseTitle(t *testing.T) {
	a := newApp(t)
	c := a.client()
	u := c.signup("alice")
	x := newAPI(t, a, c)
	mid := c.open("anime", "1")
	x.must("POST", "/items/"+mid+"/seen", obj{"state": "completed"}, nil, 200)
	var en string
	a.st.DB.QueryRow(`SELECT title FROM metadata WHERE id = ?`, mid).Scan(&en)
	a.st.DB.Exec(`UPDATE metadata SET title_ja = 'よつばと！' WHERE id = ?`, mid)
	mustNotContain(t, c.get("/media/anime").Body, "よつばと！")
	a.st.DB.Exec(`UPDATE user SET preferences = json_set(preferences, '$.language', 'ja') WHERE id = ?`, u.ID)
	for _, path := range []string{"/media/anime", "/item/" + mid, "/media/anime?q=" + url.QueryEscape("よつば"), "/media/anime?q=" + url.QueryEscape(en)} {
		mustContain(t, c.get(path).Body, "よつばと！")
	}
	mustContain(t, c.get("/item/"+mid).Body, template.HTMLEscapeString(en))
	var got struct {
		Items []struct {
			Item struct{ Title, OriginalTitle string }
		}
	}
	x.must("GET", "/media?lot=anime", nil, &got, 200)
	if got.Items[0].Item.Title != "よつばと！" {
		t.Fatalf("api = %+v", got)
	}
	m, err := a.st.Metadata(store.WithTitleLang(t.Context(), "ja"), mid)
	if err != nil || m.SourceTitle != en {
		t.Fatalf("source title = %v %v", m, err)
	}
}

// RE-14, RE-15: games are tracked by play time, and an update keeps what it
// does not send.
func TestUpdateKeepsUnsentFields(t *testing.T) {
	a := newApp(t)
	c := a.client()
	u := c.signup("alice")
	mid := "met_game"
	a.st.DB.Exec(`INSERT INTO metadata(id,lot,source,identifier,title,is_partial,last_updated_on) VALUES (?,'video_game','igdb','1','A Game',0,strftime('%Y-%m-%dT%H:%M:%fZ','now'))`, mid)
	c.post("/item/"+mid+"/seen", "state", "in_progress", "hours", "4.1", "platform", "Switch", "provider_watched_on", "Steam", "completion", "main")
	var sid string
	a.st.DB.QueryRow(`SELECT id FROM seen WHERE user_id = ?`, u.ID).Scan(&sid)
	check := func(when, state string, minutes int) {
		t.Helper()
		x, err := a.st.Seen(t.Context(), sid)
		if err != nil {
			t.Fatal(err)
		}
		if string(x.State) != state || x.ManualMinutes != minutes || x.Extra.Platform != "Switch" || x.Extra.Completion != "main" || x.ProviderWatchedOn != "Steam" {
			t.Fatalf("%s: %s %d %+v %q", when, x.State, x.ManualMinutes, x.Extra, x.ProviderWatchedOn)
		}
	}
	page := c.get("/item/" + mid).Body
	mustNotContain(t, page, `name="progress"`)
	mustContain(t, page, `name="hours"`)
	c.post("/seen/"+sid, "state", "in_progress", "hours", "12.5")
	check("time updated", "in_progress", 750)
	c.post("/seen/"+sid, "state", "on_a_hold")
	check("hold button", "on_a_hold", 750)
	x := newAPI(t, a, c)
	x.must("PATCH", "/seen/"+sid, obj{"state": "completed"}, nil, 200)
	check("patch", "completed", 750)
}

// RE-16: a work on hold is not in progress.
func TestOnHoldIsNotInProgress(t *testing.T) {
	a := newApp(t)
	c := a.client()
	u := c.signup("alice")
	mid := c.open("anime", "1")
	title := ""
	a.st.DB.QueryRow(`SELECT title FROM metadata WHERE id = ?`, mid).Scan(&title)
	listed := func() (n int) {
		a.st.DB.QueryRow(`SELECT count(*) FROM collection_entity e JOIN collection c ON c.id = e.collection_id
			WHERE c.user_id = ? AND c.system_name = 'in_progress' AND e.entity_id = ?`, u.ID, mid).Scan(&n)
		return
	}
	check := func(state string, want int) {
		t.Helper()
		c.post("/item/"+mid+"/quick", "do", "state", "value", state)
		home, err := a.st.InProgress(t.Context(), u.ID, 10)
		if err != nil {
			t.Fatal(err)
		}
		if len(home) != want || listed() != want {
			t.Fatalf("%s: home %d, list %d, want %d", state, len(home), listed(), want)
		}
	}
	check("in_progress", 1)
	check("on_a_hold", 0)
	check("in_progress", 1)
}
