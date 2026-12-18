package main

import (
	"bytes"
	"encoding/json"
	"io"
	"mime/multipart"
	"net/http"
	"os"
	"regexp"
	"strings"
	"testing"
	"time"
)

// api is one token holder talking JSON to /api/v1.
type api struct {
	t   *testing.T
	a   *app
	tok string
}

func newAPI(t *testing.T, a *app, c *client) *api {
	return &api{t: t, a: a, tok: bearer(t, c)}
}

// call sends body (nil, or anything json.Marshal takes) and decodes the answer into out.
func (x *api) call(method, path string, body any, out any) int {
	x.t.Helper()
	var rd io.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		rd = bytes.NewReader(b)
	}
	req, _ := http.NewRequest(method, x.a.ts.URL+"/api/v1"+path, rd)
	req.Header.Set("Authorization", "Bearer "+x.tok)
	req.Header.Set("Content-Type", "application/json")
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		x.t.Fatal(err)
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(res.Body)
	if out != nil && len(b) > 0 {
		if err := json.Unmarshal(b, out); err != nil {
			x.t.Fatalf("%s %s: %v in %s", method, path, err, b)
		}
	}
	return res.StatusCode
}

func (x *api) must(method, path string, body any, out any, want int) {
	x.t.Helper()
	if code := x.call(method, path, body, out); code != want {
		x.t.Fatalf("%s %s = %d, want %d", method, path, code, want)
	}
}

type obj = map[string]any

// API-1: a work entered by hand can be made, rated and edited through the API;
// only its maker may edit it.
func TestAPICustomWorks(t *testing.T) {
	a := newApp(t)
	alice, bob := a.client(), a.client()
	alice.signup("alice")
	bob.signup("bob")
	al, bo := newAPI(t, a, alice), newAPI(t, a, bob)

	var item struct {
		ID       string
		Source   string
		Title    string
		Creators []struct{ Name, Role string }
	}
	al.must("POST", "/items/custom", obj{"lot": "manga", "title": "  外道外伝  ",
		"creators": []obj{{"name": "渡邊ダイスケ"}, {"name": " "}}, "genres": []string{"crime", ""}}, &item, 201)
	if item.Source != "custom" || item.Title != "外道外伝" || len(item.Creators) != 1 || item.Creators[0].Role != "Creator" {
		t.Fatalf("custom item = %+v", item)
	}
	if code := al.call("POST", "/items/custom", obj{"lot": "manga", "title": " "}, nil); code != 400 {
		t.Fatalf("custom without title = %d", code)
	}
	if code := al.call("POST", "/items/custom", obj{"lot": "nope", "title": "x"}, nil); code != 400 {
		t.Fatalf("custom with unknown lot = %d", code)
	}
	if code := al.call("POST", "/items", obj{"lot": "manga", "source": "custom", "identifier": "x"}, nil); code != 400 {
		t.Fatalf("custom through /items = %d", code)
	}

	// edit: only the fields sent change, genres are kept
	al.must("PATCH", "/items/"+item.ID, obj{"publish_year": 2020}, &item, 200)
	var full struct {
		Item struct {
			Title       string
			PublishYear int `json:"publish_year"`
		}
		Genres []struct{ Name string }
	}
	al.must("GET", "/items/"+item.ID, nil, &full, 200)
	if full.Item.Title != "外道外伝" || full.Item.PublishYear != 2020 || len(full.Genres) != 1 {
		t.Fatalf("after edit: %+v", full)
	}
	if code := bo.call("PATCH", "/items/"+item.ID, obj{"title": "mine now"}, nil); code != 403 {
		t.Fatalf("someone else's edit = %d", code)
	}
	anime := alice.open("anime", "1")
	if code := al.call("PATCH", "/items/"+anime, obj{"title": "x"}, nil); code != 400 {
		t.Fatalf("editing a work from a source = %d", code)
	}

	// rate it like any other work
	al.must("POST", "/reviews", obj{"entity_id": item.ID, "rating": 40, "text": "退屈"}, nil, 200)
	var me struct{ Reviews []struct{ Rating float64 } }
	bo.must("GET", "/items/"+item.ID, nil, &me, 200)
	if len(me.Reviews) != 1 || me.Reviews[0].Rating != 40 {
		t.Fatalf("bob sees %+v", me.Reviews)
	}
}

// API-2: history entries can be changed and deleted, only by their owner.
func TestAPIHistory(t *testing.T) {
	a := newApp(t)
	alice, bob := a.client(), a.client()
	alice.signup("alice")
	bob.signup("bob")
	al, bo := newAPI(t, a, alice), newAPI(t, a, bob)
	mid := alice.open("manga", "1")

	var seen struct{ ID string }
	al.must("POST", "/items/"+mid+"/seen", obj{"state": "in_progress", "extra": obj{"volume": 3}, "fill_dates": true}, &seen, 200)
	var hist struct {
		History []struct {
			ID, State string
			StartedOn string `json:"started_on"`
			Extra     struct{ Volume int }
		}
	}
	al.must("GET", "/items/"+mid, nil, &hist, 200)
	if len(hist.History) != 1 || hist.History[0].Extra.Volume != 3 || hist.History[0].StartedOn != time.Now().Format("2006-01-02") {
		t.Fatalf("history = %+v", hist.History)
	}

	if code := bo.call("PATCH", "/seen/"+seen.ID, obj{"state": "dropped"}, nil); code != 404 {
		t.Fatalf("bob changing alice's history = %d", code)
	}
	if code := bo.call("DELETE", "/seen/"+seen.ID, nil, nil); code != 404 {
		t.Fatalf("bob deleting alice's history = %d", code)
	}

	var after struct {
		State      string
		FinishedOn string `json:"finished_on"`
		StartedOn  string `json:"started_on"`
		Extra      struct{ Volume int }
	}
	al.must("PATCH", "/seen/"+seen.ID, obj{"state": "completed", "extra": obj{"volume": 10}}, &after, 200)
	if after.State != "completed" || after.FinishedOn == "" || after.StartedOn == "" || after.Extra.Volume != 10 {
		t.Fatalf("after update = %+v", after)
	}
	al.must("DELETE", "/seen/"+seen.ID, nil, nil, 204)
	al.must("GET", "/items/"+mid, nil, &hist, 200)
	if len(hist.History) != 0 {
		t.Fatalf("history after delete = %+v", hist.History)
	}
}

// API-3: reviews, replies and likes keep the same privacy as the pages.
func TestAPIReviewsAndReplies(t *testing.T) {
	a := newApp(t)
	alice, bob := a.client(), a.client()
	alice.signup("alice")
	bob.signup("bob")
	al, bo := newAPI(t, a, alice), newAPI(t, a, bob)
	mid := alice.open("anime", "1")

	var pub, priv struct{ ID string }
	al.must("POST", "/reviews", obj{"entity_id": mid, "rating": 250, "text": "great"}, &pub, 200)
	al.must("POST", "/reviews", obj{"entity_lot": "metadata", "entity_id": alice.open("anime", "2"), "text": "secret", "visibility": "private"}, &priv, 200)

	var got struct{ Rating float64 }
	bo.must("GET", "/reviews/"+pub.ID, nil, &got, 200)
	if got.Rating != 100 {
		t.Fatalf("rating over 100 kept as %v", got.Rating)
	}
	if code := bo.call("GET", "/reviews/"+priv.ID, nil, nil); code != 404 {
		t.Fatalf("bob reading a private review = %d", code)
	}
	if code := bo.call("POST", "/reviews/"+priv.ID+"/comments", obj{"text": "hi"}, nil); code != 404 {
		t.Fatalf("bob replying to a private review = %d", code)
	}

	var own struct{ ID string }
	al.must("POST", "/reviews/"+priv.ID+"/comments", obj{"text": "note to self"}, &own, 200)
	if code := bo.call("POST", "/comments/"+own.ID+"/like", nil, nil); code != 404 {
		t.Fatalf("bob liking a reply under a private review = %d", code)
	}
	var c struct{ ID string }
	bo.must("POST", "/reviews/"+pub.ID+"/comments", obj{"text": "agreed"}, &c, 200)
	if code := bo.call("POST", "/reviews/"+pub.ID+"/comments", obj{"text": strings.Repeat("x", 2001)}, nil); code != 400 {
		t.Fatalf("over-long reply = %d", code)
	}
	var like struct {
		Liked bool
		Likes int
	}
	al.must("POST", "/comments/"+c.ID+"/like", nil, &like, 200)
	if !like.Liked || like.Likes != 1 {
		t.Fatalf("like = %+v", like)
	}
	al.must("POST", "/comments/"+c.ID+"/like", nil, &like, 200)
	if like.Liked || like.Likes != 0 {
		t.Fatalf("unlike = %+v", like)
	}
	var withReplies struct {
		Comments []struct{ Text, User string }
	}
	al.must("GET", "/reviews/"+pub.ID, nil, &withReplies, 200)
	if len(withReplies.Comments) != 1 || withReplies.Comments[0].User != "bob" {
		t.Fatalf("replies = %+v", withReplies.Comments)
	}

	if code := al.call("DELETE", "/comments/"+c.ID, nil, nil); code != 404 {
		t.Fatalf("alice deleting bob's reply = %d", code)
	}
	bo.must("DELETE", "/comments/"+c.ID, nil, nil, 204)
	if code := bo.call("DELETE", "/reviews/"+pub.ID, nil, nil); code != 404 {
		t.Fatalf("bob deleting alice's review = %d", code)
	}
	al.must("DELETE", "/reviews/"+pub.ID, nil, nil, 204)
	if code := al.call("GET", "/reviews/"+pub.ID, nil, nil); code != 404 {
		t.Fatalf("deleted review still there: %d", code)
	}
}

// API-4: collections can be made, filled, read, emptied and deleted; only
// the owner and collaborators can see inside, only the owner can change them.
func TestAPICollections(t *testing.T) {
	a := newApp(t)
	alice, bob, carol := a.client(), a.client(), a.client()
	alice.signup("alice")
	bu := bob.signup("bob")
	carol.signup("carol")
	al, bo, ca := newAPI(t, a, alice), newAPI(t, a, bob), newAPI(t, a, carol)
	mid := alice.open("anime", "1")

	var c struct {
		ID     string
		Fields []struct{ Name, Type string }
	}
	al.must("POST", "/collections", obj{"name": "To buy", "collaborators": []string{bu.ID},
		"fields": []obj{{"name": "price", "type": "number"}, {"name": "", "type": "string"}}}, &c, 201)
	if len(c.Fields) != 1 || c.Fields[0].Type != "number" {
		t.Fatalf("fields = %+v", c.Fields)
	}
	if code := al.call("POST", "/collections", obj{"name": "To buy"}, nil); code != 409 {
		t.Fatalf("same name twice = %d", code)
	}
	bo.must("POST", "/collections/"+c.ID+"/items", obj{"entity_id": mid, "information": obj{"price": "500", "other": "dropped"}}, nil, 200)
	if code := ca.call("POST", "/collections/"+c.ID+"/items", obj{"entity_id": mid}, nil); code != 404 {
		t.Fatalf("carol adding to alice's list = %d", code)
	}
	if code := ca.call("GET", "/collections/"+c.ID, nil, nil); code != 404 {
		t.Fatalf("carol reading alice's list = %d", code)
	}
	var inside struct {
		Total int
		Items []struct {
			EntityID    string `json:"entity_id"`
			Title       string
			AddedBy     string `json:"added_by"`
			Information map[string]string
		}
	}
	al.must("GET", "/collections/"+c.ID, nil, &inside, 200)
	if inside.Total != 1 || inside.Items[0].EntityID != mid || inside.Items[0].Title == "" ||
		inside.Items[0].Information["price"] != "500" || inside.Items[0].Information["other"] != "" {
		t.Fatalf("inside = %+v", inside)
	}
	if code := bo.call("PATCH", "/collections/"+c.ID, obj{"name": "bob's now"}, nil); code != 404 {
		t.Fatalf("collaborator renaming = %d", code)
	}
	var renamed struct{ Name, Description string }
	al.must("PATCH", "/collections/"+c.ID, obj{"description": "later"}, &renamed, 200)
	if renamed.Name != "To buy" || renamed.Description != "later" {
		t.Fatalf("partial update = %+v", renamed)
	}
	al.must("DELETE", "/collections/"+c.ID+"/items?entity_id="+mid, nil, nil, 204)
	al.must("GET", "/collections/"+c.ID, nil, &inside, 200)
	if inside.Total != 0 {
		t.Fatalf("after remove = %+v", inside)
	}

	var all []struct{ ID, System string }
	al.must("GET", "/collections", nil, &all, 200)
	for _, x := range all {
		if x.System == "watchlist" {
			if code := al.call("DELETE", "/collections/"+x.ID, nil, nil); code != 400 {
				t.Fatalf("deleting the watchlist = %d", code)
			}
			al.must("POST", "/collections/"+x.ID+"/items", obj{"entity_id": mid}, nil, 200)
		}
	}
	if code := bo.call("DELETE", "/collections/"+c.ID, nil, nil); code != 404 {
		t.Fatalf("collaborator deleting = %d", code)
	}
	al.must("DELETE", "/collections/"+c.ID, nil, nil, 204)
}

// API-5: profile, people, comparison and the read-only views answer, and
// comparison only shows public ratings.
func TestAPIProfileAndViews(t *testing.T) {
	a := newApp(t)
	alice, bob := a.client(), a.client()
	alice.signup("alice")
	bu := bob.signup("bob")
	al, bo := newAPI(t, a, alice), newAPI(t, a, bob)

	var me struct {
		Name        string
		Preferences struct {
			ReviewScale string `json:"review_scale"`
			Language    string
		}
	}
	al.must("PATCH", "/me", obj{"name": "alicia", "preferences": obj{"review_scale": "out_of_five", "language": "ja"}}, &me, 200)
	if me.Name != "alicia" || me.Preferences.ReviewScale != "out_of_five" || me.Preferences.Language != "ja" {
		t.Fatalf("me = %+v", me)
	}
	if code := al.call("PATCH", "/me", obj{"name": "bob"}, nil); code != 409 {
		t.Fatalf("taking bob's name = %d", code)
	}
	if code := al.call("PATCH", "/me", obj{"preferences": obj{"color_scheme": "pink"}}, nil); code != 400 {
		t.Fatalf("unknown color scheme = %d", code)
	}

	var users []struct{ ID, Name string }
	al.must("GET", "/users", nil, &users, 200)
	if len(users) != 2 {
		t.Fatalf("users = %+v", users)
	}

	m1, m2 := alice.open("anime", "1"), alice.open("anime", "2")
	al.must("POST", "/reviews", obj{"entity_id": m1, "rating": 100}, nil, 200)
	bo.must("POST", "/reviews", obj{"entity_id": m1, "rating": 20}, nil, 200)
	al.must("POST", "/reviews", obj{"entity_id": m2, "rating": 100}, nil, 200)
	bo.must("POST", "/reviews", obj{"entity_id": m2, "rating": 20, "visibility": "private"}, nil, 200)
	var diffs []struct {
		Mine, Theirs, Difference float64
	}
	al.must("GET", "/compare?user="+bu.ID, nil, &diffs, 200)
	if len(diffs) != 1 || diffs[0].Mine != 100 || diffs[0].Theirs != 20 {
		t.Fatalf("compare = %+v", diffs)
	}
	if code := al.call("GET", "/compare", nil, nil); code != 400 {
		t.Fatalf("compare without user = %d", code)
	}

	for _, p := range []string{"/dashboard", "/calendar", "/statistics", "/genres", "/activity", "/imports"} {
		al.must("GET", p, nil, nil, 200)
	}
	var gs struct {
		Genres []struct{ ID string }
	}
	al.must("GET", "/genres", nil, &gs, 200)
	if len(gs.Genres) > 0 {
		al.must("GET", "/genres/"+gs.Genres[0].ID, nil, nil, 200)
	}
	if code := al.call("GET", "/people/nope", nil, nil); code != 404 {
		t.Fatalf("missing person = %d", code)
	}
	if code := al.call("GET", "/groups/nope", nil, nil); code != 404 {
		t.Fatalf("missing group = %d", code)
	}
}

// API-6: an import can be started through the API and is reported there.
func TestAPIImport(t *testing.T) {
	a := newApp(t)
	alice := a.client()
	alice.signup("alice")
	al := newAPI(t, a, alice)

	send := func(fields map[string]string, file string) int {
		var buf bytes.Buffer
		mw := multipart.NewWriter(&buf)
		for k, v := range fields {
			mw.WriteField(k, v)
		}
		if file != "" {
			fw, _ := mw.CreateFormFile("file", "export.json")
			fw.Write([]byte(file))
		}
		mw.Close()
		req, _ := http.NewRequest("POST", a.ts.URL+"/api/v1/imports", &buf)
		req.Header.Set("Authorization", "Bearer "+al.tok)
		req.Header.Set("Content-Type", mw.FormDataContentType())
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		return res.StatusCode
	}
	if code := send(map[string]string{"source": "nope"}, ""); code != 400 {
		t.Fatalf("unknown source = %d", code)
	}
	if code := send(map[string]string{"source": "generic_json"}, ""); code != 400 {
		t.Fatalf("missing file = %d", code)
	}
	doc := `{"metadata":[{"lot":"anime","source_id":"Frieren","identifier":"1","source":"anilist",
		"reviews":[{"rating":"80","review":{"text":"good"}}],"collections":[],"seen_history":[{"state":"completed"}]}]}`
	if code := send(map[string]string{"source": "generic_json"}, doc); code != 202 {
		t.Fatalf("import = %d", code)
	}
	var st struct {
		Running bool
		Reports []struct {
			Success *bool
			Result  struct{ Metadata, Reviews int }
		}
	}
	deadline := time.Now().Add(10 * time.Second)
	for {
		al.must("GET", "/imports", nil, &st, 200)
		if !st.Running && len(st.Reports) == 1 && st.Reports[0].Success != nil {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("import did not finish: %+v", st)
		}
		time.Sleep(50 * time.Millisecond)
	}
	if !*st.Reports[0].Success || st.Reports[0].Result.Metadata != 1 || st.Reports[0].Result.Reviews != 1 {
		t.Fatalf("report = %+v", st.Reports[0])
	}
}

// API-7: every route is in docs/api.md, so the reference cannot fall behind.
func TestAPIRoutesAreDocumented(t *testing.T) {
	src, err := os.ReadFile("../../internal/web/h_api.go")
	if err != nil {
		t.Fatal(err)
	}
	doc, err := os.ReadFile("../../docs/api.md")
	if err != nil {
		t.Fatal(err)
	}
	routes := regexp.MustCompile(`h\("([A-Z]+) /api/v1(/[^"]*)"`).FindAllStringSubmatch(string(src), -1)
	if len(routes) < 30 {
		t.Fatalf("found only %d routes", len(routes))
	}
	for _, m := range routes {
		// the docs write path values as {id} and may add a query
		want := regexp.MustCompile("\\| " + m[1] + " \\| `" + regexp.QuoteMeta(m[2]) + "[`?\\[]")
		if !want.Match(doc) {
			t.Errorf("%s %s is not in docs/api.md", m[1], m[2])
		}
	}
}
