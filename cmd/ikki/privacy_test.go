package main

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

func reviewID(t *testing.T, a *app, userID, text string) string {
	t.Helper()
	var id string
	if err := a.st.DB.QueryRow(`SELECT id FROM review WHERE user_id = ? AND text = ?`, userID, text).Scan(&id); err != nil {
		t.Fatalf("review %q: %v", text, err)
	}
	return id
}

func bearer(t *testing.T, c *client) string {
	t.Helper()
	c.post("/settings/sharing", "action", "create_token", "name", "t")
	return regexpFind(c.get("/settings/sharing").Body, `ikki_[A-Za-z0-9_-]+`)
}

func apiGet(t *testing.T, a *app, tok, path string) string {
	t.Helper()
	req, _ := http.NewRequest("GET", a.ts.URL+path, nil)
	req.Header.Set("Authorization", "Bearer "+tok)
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(res.Body)
	return string(b)
}

// PR-1: a private review is seen by nobody else, anywhere.
func TestPrivateReviewStaysPrivate(t *testing.T) {
	a := newApp(t)
	alice, bob := a.client(), a.client()
	ua := alice.signup("alice")
	bob.signup("bob")
	mid := alice.open("anime", "1")
	alice.post("/review", "entity_id", mid, "rating", "5", "text", "PUBLIC-TEXT", "visibility", "public")
	alice.post("/review", "entity_id", mid, "rating", "1", "text", "SECRET-TEXT", "visibility", "private")
	bob.post("/review", "entity_id", mid, "rating", "3", "text", "BOB-TEXT", "visibility", "public")

	// the owner sees both
	page := alice.get("/item/" + mid).Body
	mustContain(t, page, "PUBLIC-TEXT")
	mustContain(t, page, "SECRET-TEXT")

	btok := bearer(t, bob)
	for name, body := range map[string]string{
		"item page":        bob.get("/item/" + mid).Body,
		"dashboard":        bob.get("/").Body,
		"activity":         bob.get("/activity").Body,
		"compare":          bob.get("/compare").Body,
		"person":           bob.get("/user/" + ua.ID).Body,
		"person's reviews": bob.get("/user/" + ua.ID + "?tab=reviews").Body,
		"search":           bob.get("/search?q=a").Body,
		"api item":         apiGet(t, a, btok, "/api/v1/items/"+mid),
		"api activity":     apiGet(t, a, btok, "/api/v1/activity"),
		"api ratings":      apiGet(t, a, btok, "/api/v1/users/"+ua.ID+"/ratings"),
		"bob export":       bob.get("/settings/export").Body,
	} {
		if strings.Contains(body, "SECRET-TEXT") {
			t.Errorf("%s shows alice's private review", name)
		}
		if name == "item page" || name == "api item" || name == "activity" {
			mustContain(t, body, "PUBLIC-TEXT")
		}
	}
	// the private 1-star rating must not leak into averages or the comparison
	// (alice 5 public, bob 3 public: average 4/5 and a 40% gap)
	if strings.Contains(bob.get("/compare").Body, "1/5") {
		t.Error("compare uses alice's private rating")
	}
	mustContain(t, bob.get("/item/"+mid).Body, "4/5")

	// share link: public reviews only
	alice.post("/settings/sharing", "action", "create_link", "name", "friends")
	link := regexpFind(alice.get("/settings/sharing").Body, `/share/[A-Za-z0-9_-]+`)
	share := a.client().get(link).Body
	mustContain(t, share, "PUBLIC-TEXT")
	mustNotContain(t, share, "SECRET-TEXT")

	// replying to or liking a private review is impossible for others
	secret := reviewID(t, a, ua.ID, "SECRET-TEXT")
	if r := bob.post("/review/"+secret+"/comment", "text", "peek"); r.Code != http.StatusNotFound {
		t.Errorf("comment on private review = %d", r.Code)
	}
	alice.post("/review/"+secret+"/comment", "text", "note to self")
	var cid string
	a.st.DB.QueryRow(`SELECT id FROM review_comment WHERE text = 'note to self'`).Scan(&cid)
	bob.post("/comment/" + cid + "/like")
	var likes int
	a.st.DB.QueryRow(`SELECT count(*) FROM review_comment_like`).Scan(&likes)
	if likes != 0 {
		t.Error("liked a comment on a private review")
	}
}

// PR-2: nobody can change or delete someone else's things, even by id.
func TestCannotTouchOthersData(t *testing.T) {
	a := newApp(t)
	alice, bob := a.client(), a.client()
	ua := alice.signup("alice")
	bob.signup("bob")
	mid := alice.open("anime", "1")
	alice.post("/review", "entity_id", mid, "rating", "5", "text", "MINE", "visibility", "public")
	rid := reviewID(t, a, ua.ID, "MINE")
	alice.post("/item/"+mid+"/seen", "state", "in_progress", "episode", "3")
	var sid string
	a.st.DB.QueryRow(`SELECT id FROM seen WHERE user_id = ?`, ua.ID).Scan(&sid)
	alice.post("/collections", "name", "Mine")
	var col string
	a.st.DB.QueryRow(`SELECT id FROM collection WHERE name = 'Mine'`).Scan(&col)
	alice.post("/collections/"+col+"/add", "entity_id", mid)
	alice.post("/settings/sharing", "action", "create_token", "name", "t")
	alice.post("/settings/sharing", "action", "create_link", "name", "l")
	var tokHash, linkID string
	a.st.DB.QueryRow(`SELECT token_hash FROM api_token`).Scan(&tokHash)
	a.st.DB.QueryRow(`SELECT id FROM access_link`).Scan(&linkID)
	a.turnOn("ntfy")
	alice.post("/settings/notifications", "action", "add", "lot", "ntfy", "ntfy_topic", "x")
	var npID string
	a.st.DB.QueryRow(`SELECT id FROM notification_platform`).Scan(&npID)
	a.turnOn("jellyfin")
	alice.post("/settings/integrations", "action", "create", "provider", "jellyfin_sink")
	var intID string
	a.st.DB.QueryRow(`SELECT id FROM integration`).Scan(&intID)

	snapshot := func() string {
		var out []string
		for _, q := range []string{
			`SELECT coalesce(text,'')||rating||visibility FROM review WHERE id = '` + rid + `'`,
			`SELECT state||progress||extra FROM seen WHERE id = '` + sid + `'`,
			`SELECT name||count(e.id) FROM collection c LEFT JOIN collection_entity e ON e.collection_id = c.id WHERE c.id = '` + col + `'`,
			`SELECT count(*) FROM api_token`, `SELECT is_revoked FROM access_link`,
			`SELECT count(*)||is_disabled FROM notification_platform`, `SELECT count(*)||is_disabled FROM integration`,
		} {
			var v string
			a.st.DB.QueryRow(q).Scan(&v)
			out = append(out, v)
		}
		return strings.Join(out, "|")
	}
	before := snapshot()
	for _, p := range [][]string{
		{"/review", "id", rid, "entity_id", mid, "rating", "1", "text", "HACKED", "visibility", "private"},
		{"/review/" + rid + "/delete"},
		{"/seen/" + sid, "state", "dropped"},
		{"/seen/" + sid + "/delete"},
		{"/collections", "id", col, "name", "Hacked"},
		{"/collections/" + col + "/delete"},
		{"/collections/" + col + "/remove", "entity_id", mid},
		{"/collections/" + col + "/add", "entity_id", "met_x"},
		{"/settings/sharing", "action", "delete_token", "id", tokHash},
		{"/settings/sharing", "action", "revoke_link", "id", linkID},
		{"/settings/notifications", "action", "delete", "id", npID},
		{"/settings/notifications", "action", "disable", "id", npID},
		{"/settings/integrations", "action", "delete", "id", intID},
		{"/settings/integrations", "action", "disable", "id", intID},
		{"/settings/users/" + ua.ID, "action", "delete"},
	} {
		bob.post(p[0], p[1:]...)
	}
	if after := snapshot(); after != before {
		t.Fatalf("bob changed alice's data:\nbefore %s\nafter  %s", before, after)
	}
	// and cannot read her collection
	if r := bob.get("/collections/" + col); r.Code != http.StatusNotFound {
		t.Fatalf("bob reads alice's collection: %d", r.Code)
	}
}

// PR-3: collaborators can edit a shared collection.
func TestCollectionCollaborator(t *testing.T) {
	a := newApp(t)
	alice, bob := a.client(), a.client()
	alice.signup("alice")
	ub := bob.signup("bob")
	mid := bob.open("anime", "2")
	alice.post("/collections", "name", "Together", "collaborators", ub.ID)
	var col string
	a.st.DB.QueryRow(`SELECT id FROM collection WHERE name = 'Together'`).Scan(&col)
	if r := bob.get("/collections/" + col); r.Code != 200 {
		t.Fatalf("collaborator cannot open: %d", r.Code)
	}
	bob.post("/collections/"+col+"/add", "entity_id", mid)
	mustContain(t, alice.get("/collections/"+col).Body, "Dungeon Meshi")
	// but cannot rename or delete it
	bob.post("/collections/" + col + "/delete")
	if r := alice.get("/collections/" + col); r.Code != 200 {
		t.Fatal("collaborator deleted the collection")
	}
}

// PR-4, PR-5
func TestAdminOnly(t *testing.T) {
	a := newApp(t)
	alice, bob := a.client(), a.client()
	ua := alice.signup("alice")
	ub := bob.signup("bob")
	if r := bob.get("/settings/users"); r.Code != http.StatusForbidden {
		t.Fatalf("users page for non-admin = %d", r.Code)
	}
	bob.post("/settings/users/"+ub.ID, "action", "make_admin")
	if u, _ := a.st.User(t.Context(), ub.ID); u.IsAdmin() {
		t.Fatal("bob made himself admin")
	}
	alice.post("/settings/users/"+ua.ID, "action", "disable")
	alice.post("/settings/users/"+ua.ID, "action", "remove_admin")
	if u, _ := a.st.User(t.Context(), ua.ID); !u.IsAdmin() || u.IsDisabled {
		t.Fatal("an admin changed their own account")
	}
}

// PR-6: the export holds only the user's own records.
func TestExportOnlyOwn(t *testing.T) {
	a := newApp(t)
	alice, bob := a.client(), a.client()
	alice.signup("alice")
	bob.signup("bob")
	mid := alice.open("anime", "1")
	alice.post("/review", "entity_id", mid, "rating", "5", "text", "ALICE-REVIEW", "visibility", "public")
	alice.post("/item/"+mid+"/seen", "state", "completed")
	bob.post("/review", "entity_id", mid, "rating", "2", "text", "BOB-REVIEW", "visibility", "public")
	var ex struct {
		Metadata []struct {
			Reviews     []json.RawMessage `json:"reviews"`
			SeenHistory []json.RawMessage `json:"seen_history"`
		} `json:"metadata"`
	}
	body := bob.get("/settings/export").Body
	if err := json.Unmarshal([]byte(body), &ex); err != nil {
		t.Fatal(err)
	}
	mustNotContain(t, body, "ALICE-REVIEW")
	if len(ex.Metadata) != 1 || len(ex.Metadata[0].Reviews) != 1 || len(ex.Metadata[0].SeenHistory) != 0 {
		t.Fatalf("bob's export = %s", body)
	}
}

// PR-7: revoked and expired share links are gone.
func TestShareLinks(t *testing.T) {
	a := newApp(t)
	alice := a.client()
	alice.signup("alice")
	alice.post("/settings/sharing", "action", "create_link", "name", "a")
	link := regexpFind(alice.get("/settings/sharing").Body, `/share/[A-Za-z0-9_-]+`)
	anon := a.client()
	if anon.get(link).Code != 200 {
		t.Fatal("share link does not work")
	}
	if r := anon.get(link); r.Header.Get("X-Robots-Tag") != "noindex" {
		t.Error("share page may be indexed")
	}
	a.st.DB.Exec(`UPDATE access_link SET expires_on = '2000-01-01T00:00:00.000Z'`)
	if anon.get(link).Code != http.StatusNotFound {
		t.Fatal("expired link still works")
	}
	a.st.DB.Exec(`UPDATE access_link SET expires_on = NULL`)
	var id string
	a.st.DB.QueryRow(`SELECT id FROM access_link`).Scan(&id)
	alice.post("/settings/sharing", "action", "revoke_link", "id", id)
	if anon.get(link).Code != http.StatusNotFound {
		t.Fatal("revoked link still works")
	}
	if anon.get("/share/not-a-token").Code != http.StatusNotFound {
		t.Fatal("made-up link works")
	}
}

// PR-8: webhooks only for existing, enabled integrations.
func TestWebhookAccess(t *testing.T) {
	a := newApp(t)
	alice := a.client()
	alice.signup("alice")
	a.turnOn("generic-json")
	alice.post("/settings/integrations", "action", "create", "provider", "generic_json_sink")
	var id string
	a.st.DB.QueryRow(`SELECT id FROM integration`).Scan(&id)
	post := func(path string) int {
		res, err := http.Post(a.ts.URL+path, "application/json", strings.NewReader(`{"metadata":[]}`))
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		return res.StatusCode
	}
	if c := post("/hooks/" + id); c != 200 {
		t.Fatalf("webhook = %d", c)
	}
	if c := post("/hooks/int_guess"); c != http.StatusNotFound {
		t.Fatalf("unknown webhook = %d", c)
	}
	alice.post("/settings/integrations", "action", "disable", "id", id)
	if c := post("/hooks/" + id); c == 200 {
		t.Fatal("disabled webhook accepted")
	}
}

// NO-2: only public reviews notify others, and never the author.
func TestReviewNotifications(t *testing.T) {
	var mu sync.Mutex
	var got []string
	ntfy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		mu.Lock()
		got = append(got, r.URL.Path+" "+string(b))
		mu.Unlock()
	}))
	defer ntfy.Close()
	a := newApp(t)
	alice, bob := a.client(), a.client()
	alice.signup("alice")
	bob.signup("bob")
	mid := bob.open("anime", "1")
	bob.post("/item/"+mid+"/seen", "state", "in_progress") // bob follows the work
	a.turnOn("ntfy")
	bob.post("/settings/notifications", "action", "add", "lot", "ntfy", "ntfy_url", ntfy.URL, "ntfy_topic", "bob")
	bob.post("/settings/preferences", "language", "en", "n_new_review", "on", "n_review_reply", "on")

	alice.open("anime", "1")
	alice.post("/review", "entity_id", mid, "text", "hidden thoughts", "visibility", "private")
	alice.post("/review", "entity_id", mid, "text", "great show", "visibility", "public")
	bob.post("/review", "entity_id", mid, "text", "bob's own", "visibility", "public")
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		mu.Lock()
		n := len(got)
		mu.Unlock()
		if n >= 1 {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	time.Sleep(200 * time.Millisecond)
	mu.Lock()
	defer mu.Unlock()
	if len(got) != 1 || !strings.Contains(got[0], "alice") || strings.Contains(got[0], "hidden") {
		t.Fatalf("notifications = %q", got)
	}
}

// Like Ryot, the progress of others is not shown; their public reviews are.
func TestOthersProgressHidden(t *testing.T) {
	a := newApp(t)
	alice, bob := a.client(), a.client()
	alice.signup("alice")
	bob.signup("bobby")
	mid := bob.open("anime", "1")
	bob.post("/item/"+mid+"/seen", "state", "in_progress", "episode", "14")
	mustNotContain(t, alice.get("/item/"+mid).Body, "bobby")
	bob.post("/review", "entity_id", mid, "rating", "4", "text", "halfway", "visibility", "public")
	page := alice.get("/item/" + mid).Body
	mustContain(t, page, "bobby")
	mustContain(t, page, "halfway")
	// PR-9: with a public review the reviewer's progress is part of it.
	mustContain(t, page, "up to episode 14")
}

// PR-9: what a review shows of the reviewer's history, and to whom.
func TestReviewShowsProgress(t *testing.T) {
	a := newApp(t)
	alice, bob := a.client(), a.client()
	alice.signup("alice")
	bob.signup("bobby")
	al, bo := newAPI(t, a, alice), newAPI(t, a, bob)
	mid := bob.open("manga", "m1")
	bo.must("POST", "/items/"+mid+"/seen", obj{"state": "completed", "manual_time_spent_minutes": 60, "extra": obj{"platform": "Kindle"}}, nil, 200)
	bo.must("POST", "/items/"+mid+"/seen", obj{"state": "dropped", "manual_time_spent_minutes": 45, "extra": obj{"volume": 6, "platform": "Paper"}}, nil, 200)
	var rv struct{ ID string }
	bo.must("POST", "/reviews", obj{"entity_lot": "metadata", "entity_id": mid, "rating": 80, "visibility": "private"}, &rv, 200)
	for _, p := range []string{"/item/" + mid, "/", "/activity"} {
		mustNotContain(t, alice.get(p).Body, "up to volume 6")
	}
	bo.must("POST", "/reviews", obj{"id": rv.ID, "entity_lot": "metadata", "entity_id": mid, "rating": 80, "visibility": "public"}, nil, 200)
	for _, p := range []string{"/item/" + mid, "/"} {
		mustContain(t, alice.get(p).Body, "Dropped · up to volume 6 · 1h 45m · Paper, Kindle")
	}
	var one struct {
		Progress struct {
			State     string
			Minutes   int
			Platforms []string
		}
	}
	al.must("GET", "/reviews/"+rv.ID, nil, &one, 200)
	if one.Progress.State != "dropped" || one.Progress.Minutes != 105 || len(one.Progress.Platforms) != 2 {
		t.Fatalf("progress = %+v", one.Progress)
	}
}
