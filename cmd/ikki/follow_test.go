package main

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/rurutheGeek/ikki/internal/media"
	"github.com/rurutheGeek/ikki/internal/providers/common"
	"github.com/rurutheGeek/ikki/internal/transfer"
)

// peopleSource is a source that knows companies.
type peopleSource struct {
	fakeSource
	people map[string]media.PersonDetails
	err    error
}

func (p *peopleSource) TellsNewWorks() bool { return true }
func (p *peopleSource) PersonDetails(_ context.Context, id string) (media.PersonDetails, error) {
	if p.err != nil {
		return media.PersonDetails{}, p.err
	}
	d, ok := p.people[id]
	if !ok {
		return d, media.ErrNotFound
	}
	return d, nil
}

func (p *peopleSource) game(id, title, release string, minor bool) media.PersonWork {
	p.works[id] = media.Details{Lot: media.VideoGame, Title: title, TitleJa: title + "の題"}
	return media.PersonWork{Item: media.SearchItem{Lot: media.VideoGame, Source: media.IGDB, Identifier: id, Title: title}, Role: "Development", Release: release, Minor: minor}
}

// TestFollow: FL-1 to FL-4.
func TestFollow(t *testing.T) {
	ctx := context.Background()
	a := newApp(t)
	a.srv.Imports.NewWorks = nil // the test says when
	src := &peopleSource{fakeSource: fakeSource{media.IGDB, []media.Lot{media.VideoGame}, map[string]media.Details{}}, people: map[string]media.PersonDetails{}}
	a.srv.Registry.Set(media.IGDB, src)
	day := func(n int) string { return time.Now().AddDate(0, 0, n).Format("2006-01-02") }
	soon, later := day(30), day(200)
	old, known := src.game("1", "Old Game", "2009-02-05", false), src.game("2", "Known Game", later, false)
	src.people["company:1"] = media.PersonDetails{Name: "Studio One", Works: []media.PersonWork{old, known}}
	src.people["company:2"] = media.PersonDetails{Name: "Publisher Two", Works: []media.PersonWork{known}}
	for id, key := range map[string]string{"per_one": "company:1", "per_two": "company:2"} {
		if _, err := a.st.DB.Exec(`INSERT INTO person(id, source, identifier, name) VALUES (?, 'igdb', ?, 'x')`, id, key); err != nil {
			t.Fatal(err)
		}
	}
	ann, bob := a.client(), a.client()
	ua, ub := ann.signup("ann"), bob.signup("bob")
	a.st.DB.Exec(`UPDATE user SET preferences = json_set(preferences, '$.language', 'ja') WHERE id = ?`, ub.ID)
	follow := func(c *client, id, on string) {
		t.Helper()
		if r := c.post("/person/"+id+"/follow", "on", on); r.Code != 303 || r.Location != "/person/"+id {
			t.Fatal(r.Code, r.Location)
		}
	}
	check := func(ids ...string) {
		t.Helper()
		for _, id := range ids {
			if err := a.srv.CheckPerson(ctx, id); err != nil {
				t.Fatal(err)
			}
		}
	}
	told := func(c *client) string {
		t.Helper()
		var x struct {
			Items []struct{ Kind, Message, Path string }
		}
		if err := json.Unmarshal([]byte(c.get("/api/v1/notifications").Body), &x); err != nil {
			t.Fatal(err)
		}
		var out []string
		for _, n := range x.Items {
			if n.Kind == "new_work" && strings.HasPrefix(n.Path, "/item/") {
				out = append(out, n.Message)
			}
		}
		return strings.Join(out, " | ")
	}

	page := ann.get("/person/per_one").Body
	mustContain(t, page, "Studio One")
	mustContain(t, page, `name="on" value="1"`)
	mustContain(t, ann.get("/following").Body, "Nobody followed yet.")
	follow(ann, "per_one", "1")
	follow(ann, "per_two", "1")
	follow(bob, "per_one", "1")
	mustContain(t, ann.get("/person/per_one").Body, `name="on" value="0"`)
	if due, _ := a.st.WorksDue(ctx, time.Hour); len(due) != 2 {
		t.Fatalf("due = %v", due)
	}

	// what was known when it began is no news, but it is listed
	check("per_one", "per_two")
	if got := told(ann) + told(bob); got != "" {
		t.Fatalf("told at once: %s", got)
	}
	list := ann.get("/following").Body
	mustContain(t, list, `href="/person/per_one"`)
	mustContain(t, list, "Known Game")
	mustContain(t, list, later)
	if strings.Contains(list, "Old Game") {
		t.Fatal("an old game is to come")
	}
	if due, _ := a.st.WorksDue(ctx, time.Hour); len(due) != 0 {
		t.Fatalf("asked again too soon: %v", due)
	}

	// new: one with a day, an edition of it, an old one just added, one without a day
	fresh := src.game("3", "New Game", soon, false)
	edition, added, undated := src.game("4", "New Game: Big Box", soon, true), src.game("5", "Forgotten Game", "1998-01-01", false), src.game("6", "Secret Game", "", false)
	all := []media.PersonWork{old, known, fresh, edition, added, undated}
	src.people["company:1"] = media.PersonDetails{Name: "Studio One", Works: all}
	src.people["company:2"] = media.PersonDetails{Name: "Publisher Two", Works: []media.PersonWork{known, fresh}}
	check("per_one", "per_two", "per_one")
	if got, want := told(ann), "New by Studio One: New Game ("+soon+")"; got != want { // once, though both made it
		t.Fatalf("ann: %q, want %q", got, want)
	}
	if got, want := told(bob), "Studio One の新作「New Gameの題」（"+soon+"）"; got != want {
		t.Fatalf("bob: %q, want %q", got, want)
	}
	mustContain(t, ann.get("/person/per_one").Body, "Secret Game") // the page has them all
	// it gets a day later
	all[5] = src.game("6", "Secret Game", later, false)
	check("per_one")
	mustContain(t, told(ann), "Secret Game ("+later+")")

	// a source that is down says so and loses nothing
	src.err = &common.StatusError{Code: 503, Msg: "down"}
	if err := a.srv.CheckPerson(ctx, "per_one"); err == nil {
		t.Fatal("no error from a source that is down")
	}
	src.err = nil
	mustContain(t, ann.get("/following").Body, "New Game")

	// others see it on the page of the user, and in the API
	mustContain(t, bob.get("/user/"+ua.ID+"?tab=following").Body, `href="/person/per_two"`)
	mustContain(t, bob.get("/user/"+ua.ID+"?tab=following").Body, "New Game") // and what is to come
	var f struct {
		People []struct{ ID string }
		Coming []struct{ Release string }
	}
	json.Unmarshal([]byte(bob.get("/api/v1/users/"+ua.ID+"/following").Body), &f)
	if len(f.People) != 2 || len(f.Coming) != 3 || f.Coming[0].Release != soon {
		t.Fatalf("api: %+v", f)
	}

	// off in the settings; and nobody is told after leaving
	a.st.DB.Exec(`UPDATE user SET preferences = json_set(preferences, '$.notifications.new_work', json('false')) WHERE id = ?`, ub.ID)
	follow(ann, "per_one", "0")
	before := told(ann) + told(bob)
	all = append(all, src.game("7", "Last Game", soon, false))
	src.people["company:1"] = media.PersonDetails{Name: "Studio One", Works: all}
	check("per_one")
	if got := told(ann) + told(bob); got != before {
		t.Fatalf("told: %s", got)
	}
	// followed again after nobody did: it starts anew
	follow(bob, "per_one", "0")
	a.st.WorksDue(ctx, time.Hour)
	src.people["company:1"] = media.PersonDetails{Name: "Studio One", Works: append(all, src.game("8", "Meanwhile", soon, false))}
	follow(ann, "per_one", "1")
	check("per_one")
	if strings.Contains(told(ann), "Meanwhile") {
		t.Fatal("told about what came out while nobody followed")
	}

	// it moves with an export
	var out strings.Builder
	if err := transfer.Export(ctx, a.st, ua.ID, &out); err != nil {
		t.Fatal(err)
	}
	var exp transfer.CompleteExport
	if err := json.Unmarshal([]byte(out.String()), &exp); err != nil {
		t.Fatal(err)
	}
	carl := a.client()
	uc := carl.signup("carl")
	if _, err := transfer.Apply(ctx, a.st, uc.ID, exp); err != nil {
		t.Fatal(err)
	}
	if ps, _ := a.st.Following(ctx, uc.ID); len(ps) != 2 {
		t.Fatalf("after the import: %d", len(ps))
	}
}

// TestFollowUndated: a source without dates tells by what was not there before.
func TestFollowUndated(t *testing.T) {
	ctx := context.Background()
	a := newApp(t)
	a.srv.Imports.NewWorks = nil
	src := &peopleSource{fakeSource: fakeSource{media.MangaUpdates, []media.Lot{media.Manga}, map[string]media.Details{"1": {Lot: media.Manga, Title: "First"}, "2": {Lot: media.Manga, Title: "Second", TitleJa: "二作目"}}}, people: map[string]media.PersonDetails{}}
	a.srv.Registry.Set(media.MangaUpdates, src)
	w := func(id, title string) media.PersonWork {
		return media.PersonWork{Item: media.SearchItem{Lot: media.Manga, Source: media.MangaUpdates, Identifier: id, Title: title}, Role: "Author"}
	}
	src.people["9"] = media.PersonDetails{Name: "Author", Undated: true, Works: []media.PersonWork{w("1", "First")}}
	a.st.DB.Exec(`INSERT INTO person(id, source, identifier, name) VALUES ('per_a', 'manga_updates', '9', 'x')`)
	c := a.client()
	u := c.signup("ann")
	a.st.DB.Exec(`UPDATE user SET preferences = json_set(preferences, '$.language', 'ja') WHERE id = ?`, u.ID)
	c.get("/person/per_a")
	c.post("/person/per_a/follow", "on", "1")
	a.srv.CheckPerson(ctx, "per_a")
	src.people["9"] = media.PersonDetails{Name: "Author", Undated: true, Works: []media.PersonWork{w("1", "First"), w("2", "Second")}}
	a.srv.CheckPerson(ctx, "per_a")
	ns, _ := a.st.Notifications(ctx, u.ID, 10, 0)
	if len(ns) != 1 || ns[0].Message != "Author の新作「二作目」" {
		t.Fatalf("notifications = %+v", ns)
	}
	if ws, _ := a.st.ComingWorks(ctx, u.ID, 10); len(ws) != 0 {
		t.Fatalf("works of an unknown day are to come: %d", len(ws))
	}
	// a source that tells nothing has no button
	a.st.DB.Exec(`INSERT INTO person(id, source, identifier, name) VALUES ('per_b', 'itunes', '9', 'x')`)
	if strings.Contains(c.get("/person/per_b").Body, "/person/per_b/follow") {
		t.Fatal("a button that does nothing")
	}
	x := newAPI(t, a, c)
	var p struct{ Person struct{ Followed bool } }
	x.must("DELETE", "/people/per_a/follow", nil, nil, 204)
	if x.must("GET", "/people/per_a", nil, &p, 200); p.Person.Followed {
		t.Fatal("still followed")
	}
	x.must("PUT", "/people/per_a/follow", nil, nil, 204)
	if x.must("GET", "/people/per_a", nil, &p, 200); !p.Person.Followed {
		t.Fatal("not followed")
	}
	x.must("PUT", "/people/nobody/follow", nil, nil, 404)
	x.must("GET", "/users/nobody/following", nil, nil, 404)
	if r := c.post("/person/nobody/follow", "on", "1"); r.Code != 404 {
		t.Fatalf("nobody = %d", r.Code)
	}
}
