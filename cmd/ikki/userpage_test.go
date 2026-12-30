package main

import (
	"regexp"
	"strings"
	"testing"
	"time"
)

// TestUserPage: UP-1 to UP-4.
func TestUserPage(t *testing.T) {
	a := newApp(t)
	alice, bob := a.client(), a.client()
	ua := alice.signup("alice")
	bob.signup("bob")
	frieren, meshi, vinland := alice.open("anime", "1"), alice.open("anime", "2"), alice.open("manga", "m1")
	alice.post("/review", "entity_id", frieren, "rating", "4", "text", "quiet and kind", "visibility", "public")
	alice.post("/review", "entity_id", meshi, "rating", "1", "text", "SECRET", "visibility", "private")
	time.Sleep(2 * time.Millisecond) // times are kept to the millisecond, and the newest comes first
	alice.post("/review", "entity_id", vinland, "rating", "5", "visibility", "public")
	page := "/user/" + ua.ID

	// the numbers count what the viewer may see
	x := newAPI(t, a, bob)
	var sum struct {
		Works, Rated, Reviews int
		Average               float64
		Stars                 [5]int
		Kinds                 []struct {
			Lot   string
			Count int
		}
	}
	x.must("GET", "/users/"+ua.ID+"/summary", nil, &sum, 200)
	if sum.Works != 2 || sum.Rated != 2 || sum.Reviews != 1 || sum.Average != 90 || sum.Stars != [5]int{0, 0, 0, 1, 1} || len(sum.Kinds) != 2 {
		t.Fatalf("bob sees %+v", sum)
	}
	newAPI(t, a, alice).must("GET", "/users/"+ua.ID+"/summary", nil, &sum, 200)
	if sum.Works != 3 || sum.Reviews != 2 || sum.Stars != [5]int{1, 0, 0, 1, 1} {
		t.Fatalf("alice sees %+v", sum)
	}
	x.must("GET", "/users/nobody/summary", nil, nil, 404)

	// every tab and filter
	titles := map[string]string{"F": "Frieren", "M": "Dungeon Meshi", "V": "Vinland Saga"}
	shown := func(query string) (got string) {
		body := bob.get(page + query).Body
		body = body[strings.Index(body, `class="tabs"`):]
		at := map[string]int{}
		for k, v := range titles {
			if i := regexp.MustCompile(`class="title"[^>]*>` + v).FindStringIndex(body); i != nil {
				at[k] = i[0]
			}
		}
		for len(at) > 0 {
			best := ""
			for k, i := range at {
				if best == "" || i < at[best] {
					best = k
				}
			}
			got += best
			delete(at, best)
		}
		return got
	}
	for query, want := range map[string]string{
		"": "VF", "?sort=rating": "VF", "?sort=lowest": "FV", "?sort=title": "FV", "?stars=5": "V", "?stars=4": "F", "?stars=1": "", "?stars=none": "",
		"?stars=nonsense&sort=nonsense": "VF", "?q=vin": "V", "?q=zzz": "", "?lot=anime": "F", "?lot=manga&stars=4": "", "?genre=nonsense": "",
		"?tab=reviews": "F", "?tab=reviews&stars=5": "", "?tab=reviews&lot=anime&stars=4&sort=title": "F", "?tab=reviews&q=vin": "", "?tab=following": "",
	} {
		if got := shown(query); got != want {
			t.Errorf("%s shows %q, want %q", query, got, want)
		}
	}
	mustNotContain(t, bob.get(page+"?tab=reviews").Body, "SECRET")

	// the choices stay when the tab changes
	body := bob.get(page + "?stars=4&lot=anime").Body
	mustContain(t, body, `href="`+page+`?lot=anime&amp;stars=4&tab=reviews"`)
	mustContain(t, body, `<option value="4" selected>`)
	mustNotContain(t, alice.get(page).Body, `name="new"`) // makes no sense for oneself
}
