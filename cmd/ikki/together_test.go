package main

import (
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/rurutheGeek/ikki/internal/media"
)

// TG-1, TG-2: ratings of others are on the cards, private ones nowhere.
func TestRatingsOfOthers(t *testing.T) {
	a := newApp(t)
	alice, bob := a.client(), a.client()
	ua := alice.signup("alice")
	bob.signup("bob")
	open, secret, manga := alice.open("anime", "1"), alice.open("anime", "2"), alice.open("manga", "m1")
	alice.post("/review", "entity_id", open, "rating", "2", "visibility", "public")
	alice.post("/review", "entity_id", secret, "rating", "1", "visibility", "private")
	alice.post("/review", "entity_id", manga, "rating", "5", "visibility", "public")
	for _, id := range []string{open, secret} {
		bob.post("/item/"+id+"/quick", "do", "state", "value", "in_progress")
	}

	const badge = `class="others pill" title="alice `
	for _, path := range []string{"/", "/media/anime", "/search?q=e", "/item/" + open + "/quick"} {
		mustContain(t, bob.get(path).Body, badge+`2/5"`)
		mustNotContain(t, bob.get(path).Body, badge+`1/5"`)
	}
	mustNotContain(t, alice.get("/media/anime").Body, "others pill")
	mustContain(t, bob.get("/item/"+open).Body, `href="/user/`+ua.ID+`"`)
	mustNotContain(t, bob.get("/item/"+secret).Body, `<a class="chip" href="/user/`+ua.ID)

	titles := func(c *client, query string) string {
		t.Helper()
		body := c.get("/user/" + ua.ID + query).Body
		var out []string
		for _, x := range []string{"Frieren", "Dungeon Meshi", "Vinland Saga"} {
			if strings.Contains(body, `<div class="title">`+x) {
				out = append(out, x)
			}
		}
		return strings.Join(out, ",")
	}
	for query, want := range map[string]string{"": "Frieren,Vinland Saga", "?lot=manga": "Vinland Saga", "?new=1": "Vinland Saga", "?lot=anime&new=1": ""} {
		if got := titles(bob, query); got != want {
			t.Errorf("alice's page%s shows bob %q, want %q", query, got, want)
		}
	}
	if got := titles(alice, ""); got != "Frieren,Dungeon Meshi,Vinland Saga" {
		t.Errorf("alice's own page = %q", got)
	}
	best := bob.get("/user/" + ua.ID + "?sort=rating").Body
	if strings.Index(best, "Vinland Saga") > strings.Index(best, "Frieren") {
		t.Error("not best first")
	}
	if c := bob.get("/user/nobody").Code; c != http.StatusNotFound {
		t.Errorf("unknown person = %d", c)
	}

	x := newAPI(t, a, bob)
	var rated struct {
		Total int
		Items []struct {
			Item   struct{ Title string }
			Rating float64
		}
	}
	x.must("GET", "/users/"+ua.ID+"/ratings?sort=rating", nil, &rated, 200)
	if rated.Total != 2 || rated.Items[0].Item.Title != "Vinland Saga" || rated.Items[0].Rating != 100 {
		t.Errorf("ratings = %+v", rated)
	}
	x.must("GET", "/users/"+ua.ID+"/ratings?unrecorded=true", nil, &rated, 200)
	if rated.Total != 1 {
		t.Errorf("unrecorded = %+v", rated)
	}
	var mine struct {
		Total int
		Items []struct {
			Item   struct{ Title string }
			Others []struct {
				User   string
				Rating float64
			}
		}
	}
	x.must("GET", "/media", nil, &mine, 200) // every kind
	if mine.Total != 2 {
		t.Errorf("media = %+v", mine)
	}
	for _, it := range mine.Items {
		if want := map[string]int{"Frieren": 1}[it.Item.Title]; len(it.Others) != want {
			t.Errorf("%s: others = %+v", it.Item.Title, it.Others)
		}
	}
	x.must("GET", "/media?lot=nonsense", nil, nil, 400)
	x.must("GET", "/users/nobody/ratings", nil, nil, 404)
}

// TG-3: one more episode, chapter or volume.
func TestNext(t *testing.T) {
	a := newApp(t)
	c := a.client()
	u := c.signup("alice")
	ctx := t.Context()
	next := func(id, counter string) resp { return c.post("/item/"+id+"/quick", "do", "next", "value", counter) }

	show := c.open("show", "s1")
	for range 10 { // season 1 has nine episodes
		next(show, "episode")
	}
	x := a.st.LatestSeen(ctx, u.ID, show)
	if x.Extra.Season != 2 || x.Extra.Episode != 1 || x.State != media.InProgress {
		t.Errorf("after ten = %+v %s", x.Extra, x.State)
	}
	mustContain(t, c.get("/").Body, "data-next")
	for range 9 {
		next(show, "episode")
	}
	if x = a.st.LatestSeen(ctx, u.ID, show); x.Extra.Episode != 10 || x.State != media.Completed {
		t.Errorf("at the end = %+v %s", x.Extra, x.State)
	}
	if r := next(show, "episode"); r.Code != http.StatusBadRequest {
		t.Errorf("after the end = %d", r.Code)
	}
	if hist, _ := a.st.History(ctx, u.ID, show); len(hist) != 1 {
		t.Errorf("%d entries, want 1", len(hist))
	}

	manga := c.open("manga", "m1")
	next(manga, "volume")
	token := undoRe.FindStringSubmatch(next(manga, "volume").Body)[1]
	if x = a.st.LatestSeen(ctx, u.ID, manga); x.Extra.Volume != 2 {
		t.Errorf("volume = %+v", x.Extra)
	}
	c.post("/item/"+manga+"/quick", "do", "undo", "token", token)
	if x = a.st.LatestSeen(ctx, u.ID, manga); x.Extra.Volume != 1 {
		t.Errorf("undone = %+v", x.Extra)
	}

	movie := c.open("movie", "f1")
	if r := next(movie, ""); r.Code != http.StatusBadRequest {
		t.Errorf("one more film = %d", r.Code)
	}

	api := newAPI(t, a, c)
	var got struct {
		State string
		Extra struct{ Volume, Chapter float64 }
	}
	api.must("POST", "/items/"+manga+"/next", nil, &got, 200)
	if got.Extra.Volume != 2 {
		t.Errorf("api = %+v", got)
	}
	api.must("POST", "/items/"+manga+"/next", map[string]string{"counter": "chapter"}, &got, 200)
	if got.Extra.Volume != 2 || got.Extra.Chapter != 1 {
		t.Errorf("api chapter = %+v", got)
	}
	api.must("POST", "/items/"+show+"/next", nil, nil, 409)
	api.must("POST", "/items/"+movie+"/next", nil, nil, 400)
	api.must("POST", "/items/nothing/next", nil, nil, 404)
}

// TG-4, TG-5: the records on the page of a work.
func TestItemPageRecords(t *testing.T) {
	a := newApp(t)
	c := a.client()
	u := c.signup("alice")
	ctx := t.Context()
	id := c.open("manga", "m1")
	do := func(kv ...string) resp {
		t.Helper()
		r := c.post("/item/"+id+"/quick", append([]string{"view", "item"}, kv...)...)
		if r.Code != 200 {
			t.Fatalf("%v = %d", kv, r.Code)
		}
		mustContain(t, r.Body, `id="mine" data-live`)
		return r
	}

	r := do("do", "progress", "volume", "3", "chapter", "20.5")
	if m, _ := url.PathUnescape(r.Header.Get("X-Ikki-Message")); m == "" || r.Header.Get("X-Ikki-Undo") == "" {
		t.Errorf("headers = %v", r.Header)
	}
	do("do", "progress", "volume", "4")
	x := a.st.LatestSeen(ctx, u.ID, id)
	if x.Extra.Volume != 4 || x.Extra.Chapter != 20.5 || x.State != media.InProgress {
		t.Errorf("progress = %+v %s", x.Extra, x.State)
	}
	do("do", "state", "value", "on_a_hold")
	do("do", "progress", "volume", "5", "chapter", "20.5")
	if x = a.st.LatestSeen(ctx, u.ID, id); x.State != media.OnAHold || x.Extra.Volume != 5 {
		t.Errorf("on hold = %+v %s", x.Extra, x.State)
	}
	do("do", "progress", "volume", "27")
	if hist, _ := a.st.History(ctx, u.ID, id); len(hist) != 1 {
		t.Errorf("%d entries, want 1", len(hist))
	}

	// the text is saved apart from the rating
	do("do", "rate", "value", "4")
	c.post("/review", "entity_id", id, "own", "1", "text", "WORDS", "visibility", "public")
	rev, err := a.st.RatedReview(ctx, u.ID, id)
	if err != nil || rev == nil || rev.Rating == nil || *rev.Rating != 80 || rev.Text != "WORDS" {
		t.Fatalf("review = %+v %v", rev, err)
	}
	var n int
	a.st.DB.QueryRow(`SELECT count(*) FROM review`).Scan(&n)
	if n != 1 {
		t.Errorf("%d reviews, want 1", n)
	}

	// every row is there before anything is recorded
	fresh := c.get("/item/" + c.open("anime", "3")).Body
	for _, want := range []string{`class="everyone"`, `data-do="rate"`, `data-do="state"`, `name="episode"`, `data-do="next"`, `data-do="list"`, `class="memo"`} {
		mustContain(t, fresh, want)
	}
}

// TG-6: one search for every kind.
func TestSearchEverything(t *testing.T) {
	a := newApp(t)
	c := a.client()
	c.signup("alice")
	id := c.open("anime", "1")
	c.post("/item/"+id+"/quick", "do", "state", "value", "completed")

	page := c.get("/search?q=fri").Body
	mustContain(t, page, `data-item="`+id+`"`)
	mustContain(t, page, `data-lots="anime,`)
	mustNotContain(t, c.get("/search?q=zzz").Body, "data-item=")

	part := c.get("/search/anime?q=fri").Body
	mustContain(t, part, `data-item="`+id+`"`) // with the marks of the stored work
	mustContain(t, part, "/media/anime/search?q=fri")
	if r := c.get("/search/anime?q=zzz"); r.Code != http.StatusNoContent {
		t.Errorf("nothing found = %d", r.Code)
	}
	if r := c.get("/search/anime?q=fail"); r.Code != 200 || strings.Contains(r.Body, "data-item") {
		t.Errorf("source down = %d %s", r.Code, r.Body)
	}
	for _, bad := range []string{"/search/anime", "/search/nonsense?q=a"} {
		if r := c.get(bad); r.Code != http.StatusBadRequest {
			t.Errorf("%s = %d", bad, r.Code)
		}
	}
	if r := a.client().get("/search/anime?q=fri"); strings.Contains(r.Body, "Frieren") {
		t.Error("search without signing in")
	}
}
