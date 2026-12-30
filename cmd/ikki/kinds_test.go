package main

import (
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/rurutheGeek/ikki/internal/media"
	"github.com/rurutheGeek/ikki/internal/plugins/plugintest"
)

const placesJSON = `{"id":"places","name":"Places","version":"1.0","api":1,
	"lots":[{"id":"place","name":{"en":"Places","ja":"場所"},"icon":"note","states":["completed"],"card":"area",
		"fields":[{"name":"area","label":{"en":"Area","ja":"エリア"}},
			{"name":"address","label":"Address","link":"https://maps.example/?q={title}%20{value}"},
			{"name":"site","label":"Site","type":"url"},{"name":"seats","label":"Seats","type":"number"}],
		"entry_fields":[{"name":"orders","label":{"en":"Orders","ja":"注文"},"type":"rows","shared":true,"columns":[
				{"name":"item","label":"Item"},{"name":"price","label":"Price","type":"number","unit":{"en":" yen","ja":"円"}}]},
			{"name":"with","label":"With"}],
		"genres":[{"en":"Ramen","ja":"ラーメン"}],
		"words":{"completed":{"en":"Visited","ja":"行った"},"watchlist":{"en":"Want to go","ja":"行きたい"},"add_entry":{"en":"Add a visit","ja":"訪問を記録"},"title":{"en":"Name","ja":"店名"}}},
	{"id":"beer","name":"Beers","icon":"book","parts":["time_spent","creators"]}]}`

// placesApp has a plugin with two kinds of works and no script.
func placesApp(t *testing.T) (*app, string) {
	a, dir := pluginApp(t)
	writePlugin(t, dir, "places", map[string]string{"plugin.json": placesJSON})
	t.Cleanup(func() { media.SetKinds(nil) })
	return a, dir
}

func writePlugin(t *testing.T, dir, id string, files map[string]string) {
	t.Helper()
	os.MkdirAll(filepath.Join(dir, id), 0o755)
	for name, body := range files {
		if err := os.WriteFile(filepath.Join(dir, id, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

func (c *client) postForm(path string, v url.Values) resp {
	var kv []string
	for k, l := range v {
		for _, x := range l {
			kv = append(kv, k, x)
		}
	}
	return c.post(path, kv...)
}

func (c *client) place(t *testing.T) string {
	t.Helper()
	r := c.post("/media/place/create", "title", "Menya", "field_area", "Shibuya", "field_address", "1-2-3 & more", "field_site", "https://menya.example/",
		"field_seats", "１２", "genres", "ラーメン, Late")
	if r.Code != 303 || !strings.HasPrefix(r.Location, "/item/") {
		t.Fatalf("create = %d %q", r.Code, r.Location)
	}
	return strings.TrimPrefix(r.Location, "/item/")
}

// KI-1, KI-2: a kind of a plugin is there for those who turned the plugin on,
// and works like the others, in its own words and with its own fields.
func TestKindOfPlugin(t *testing.T) {
	a, _ := placesApp(t)
	alice, bob := a.client(), a.client()
	u := alice.signup("alice")
	bob.signup("bob")
	mustContain(t, alice.get("/settings/plugins").Body, "Places")
	mustNotContain(t, alice.get("/").Body, "/media/place")
	alice.post("/settings/plugins", "plugin", "places", "plugin", "genres", "plugin", "statistics", "plugin", "calendar")
	for _, p := range []string{"/", "/settings"} {
		mustContain(t, alice.get(p).Body, "Places")
		mustNotContain(t, bob.get(p).Body, "Places")
	}
	mustContain(t, alice.get("/settings/plugins/places").Body, "Beers")

	form := alice.get("/media/place/create").Body
	for _, w := range []string{`name="field_area"`, `name="field_seats"`, ">Name<"} {
		mustContain(t, form, w)
	}
	for _, w := range []string{`name="creators"`, `name="publish_date"`} {
		mustNotContain(t, form, w)
	}
	mustContain(t, alice.get("/media/beer/create").Body, `name="creators"`)

	id := alice.place(t)
	page := alice.get("/item/" + id).Body
	for _, w := range []string{"Shibuya", `href="https://maps.example/?q=Menya%201-2-3%20%26%20more"`, `href="https://menya.example/"`, ">menya.example<",
		"Add a visit", "Visited", "Want to go", ">Ramen<", ">Late<", `name="field_orders.price"`, `name="field_with"`, "/item/" + id + "/edit"} {
		mustContain(t, page, w)
	}
	for _, w := range []string{"On hold", "Dropped", ">Owned<", `name="started_on"`, `name="provider_watched_on"`, `name="hours"`, `name="progress"`} {
		mustNotContain(t, page, w)
	}

	// a visit: what was ordered, with empty rows and full-width digits
	r := alice.postForm("/item/"+id+"/seen", url.Values{"state": {"in_progress"}, "finished_on": {"2026-01-02"}, "field_orders": {"rows"},
		"field_orders.item": {"Special", "", "Beer"}, "field_orders.price": {"1,２80", "", "500.5"}, "field_with": {"Carol"}})
	if r.Code != 303 {
		t.Fatalf("visit = %d", r.Code)
	}
	s := seens(t, a, u.ID, id)
	if len(s) != 1 || s[0].State != "completed" || !strings.Contains(s[0].Extra, `"price":"1280"`) {
		t.Fatalf("visits = %+v", s)
	}
	page = alice.get("/item/" + id).Body
	for _, w := range []string{"Special 1,280 yen", "Beer 500.5 yen", "1,780.5 yen", "Carol"} {
		mustContain(t, page, w)
	}
	// a form without the fields keeps them, one with empty ones clears them
	alice.post("/seen/"+s[0].ID, "state", "completed", "finished_on", "2026-01-03")
	if got := seens(t, a, u.ID, id)[0].Extra; !strings.Contains(got, "Special") || !strings.Contains(got, "Carol") {
		t.Fatalf("after changing the date: %s", got)
	}
	alice.post("/seen/"+s[0].ID, "state", "completed", "field_with", "")
	if got := seens(t, a, u.ID, id)[0].Extra; !strings.Contains(got, "Special") || strings.Contains(got, "Carol") {
		t.Fatalf("after clearing a field: %s", got)
	}
	alice.post("/seen/"+s[0].ID, "state", "completed", "field_with", "Carol")

	list := alice.get("/media/place").Body
	for _, w := range []string{"Menya", "Shibuya", "Visited", "Ramen", `name="genre"`} {
		mustContain(t, list, w)
	}
	for _, w := range []string{"On hold", `value="time_spent"`, "/media/place/search"} {
		mustNotContain(t, list, w)
	}
	for _, p := range []string{"/", "/statistics", "/collections", "/user/" + u.ID, "/calendar", "/media/place?state=completed&sort=title", "/media/place?sort=time_spent", "/search?q=Menya", "/item/" + id + "/quick"} {
		if r := alice.get(p); r.Code != 200 && r.Code != 303 {
			t.Errorf("%s = %d", p, r.Code)
		}
	}
	mustNotContain(t, alice.get("/item/"+id+"/quick").Body, "Dropped")
	if r := alice.post("/item/"+id+"/quick", "do", "state", "value", "dropped"); r.Code != 400 {
		t.Errorf("a state the kind does not have = %d", r.Code)
	}

	// others see what is shared, with the review
	alice.post("/review", "entity_lot", "metadata", "entity_id", id, "rating", "4", "text", "Good broth", "visibility", "public")
	theirs := bob.get("/item/" + id).Body
	mustContain(t, theirs, "Good broth")
	mustContain(t, theirs, "Special 1,280 yen")
	mustNotContain(t, theirs, "Carol")
	mustNotContain(t, bob.get("/user/"+u.ID).Body, "Carol")
}

// KI-3: the maker of a work entered by hand can change it, others cannot.
func TestEditByHand(t *testing.T) {
	a, _ := placesApp(t)
	admin, alice, bob := a.client(), a.client(), a.client()
	admin.signup("admin")
	admin.get("/settings/plugins") // finds what is in the folder
	alice.signup("alice")
	bob.signup("bob")
	api := newAPI(t, a, alice)
	id := alice.place(t)
	path := "/item/" + id + "/edit"
	mustContain(t, alice.get(path).Body, `value="Shibuya"`)
	mustContain(t, admin.get(path).Body, `value="Shibuya"`)
	if bob.get(path).Code != 404 || bob.post(path, "title", "Mine").Code != 404 {
		t.Fatal("bob can change it")
	}
	mustNotContain(t, bob.get("/item/"+id).Body, path)
	if r := alice.post(path, "title", " "); r.Code != 400 {
		t.Fatalf("without a title = %d", r.Code)
	}
	if r := alice.post(path, "title", "Menya 2", "field_area", "Shinjuku", "genres", "Ramen"); r.Location != "/item/"+id {
		t.Fatalf("edit = %d %s", r.Code, r.Location)
	}
	page := bob.get("/item/" + id).Body
	for _, w := range []string{"Menya 2", "Shinjuku", "1-2-3", "Ramen"} { // the address was not sent
		mustContain(t, page, w)
	}
	mustNotContain(t, page, ">Late<")

	// one of ikki's own kinds, with what the form does not ask about
	r := api.raw("POST", "/items/custom", `{"lot":"manga","title":"外道外伝","original_title":"Gedo","creators":[{"name":"A","role":"Story"}],"images":["https://x.example/1.png","https://x.example/2.png"],"specifics":{"volumes":3}}`)
	var made struct{ ID string }
	json.Unmarshal([]byte(r.Body), &made)
	mustContain(t, alice.get("/item/"+made.ID+"/edit").Body, `name="volumes" min="0" value="3"`)
	alice.post("/item/"+made.ID+"/edit", "title", "外道外伝", "creators", "A, B", "volumes", "4", "image", "https://x.example/3.png")
	got := api.raw("GET", "/items/"+made.ID, "").Body
	for _, w := range []string{"Gedo", "Story", `"volumes":4`, "3.png", "2.png", `"B"`} {
		mustContain(t, got, w)
	}
	if other := alice.open("anime", "1"); alice.get("/item/"+other+"/edit").Code != 404 {
		t.Fatal("a work of a source can be changed")
	}
}

// raw calls the API with a body as it is and gives the answer as text.
func (x *api) raw(method, path, body string) resp {
	x.t.Helper()
	req, _ := http.NewRequest(method, x.a.ts.URL+"/api/v1"+path, strings.NewReader(body))
	req.Header.Set("Authorization", "Bearer "+x.tok)
	req.Header.Set("Content-Type", "application/json")
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		x.t.Fatal(err)
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(res.Body)
	return resp{Code: res.StatusCode, Body: string(b)}
}

// KI-4: removing the plugin keeps the records; adding it again brings
// everything back.
func TestKindWithoutItsPlugin(t *testing.T) {
	a, dir := placesApp(t)
	alice := a.client()
	u := alice.signup("alice")
	alice.get("/settings/plugins")
	alice.post("/settings/plugins", "plugin", "places", "plugin", "statistics")
	id := alice.place(t)
	alice.post("/item/"+id+"/seen", "field_orders", "rows", "field_orders.item", "Special", "field_orders.price", "900", "finished_on", "2026-01-02")
	alice.post("/review", "entity_lot", "metadata", "entity_id", id, "rating", "4", "visibility", "public")
	export := alice.get("/settings/export").Body
	mustContain(t, export, `"price": "900"`)

	os.RemoveAll(filepath.Join(dir, "places"))
	alice.get("/settings/plugins")
	for _, p := range []string{"/", "/item/" + id, "/item/" + id + "/edit", "/item/" + id + "/quick", "/statistics", "/collections", "/user/" + u.ID, "/settings"} {
		if r := alice.get(p); r.Code != 200 {
			t.Errorf("%s = %d", p, r.Code)
		}
	}
	if r := alice.get("/media/place"); r.Code != 404 {
		t.Errorf("its list = %d", r.Code)
	}
	s := seens(t, a, u.ID, id)
	alice.post("/seen/"+s[0].ID, "state", "completed", "finished_on", "2026-01-05") // must not lose what was ordered
	alice.post("/settings/preferences", "lots", "anime")

	writePlugin(t, dir, "places", map[string]string{"plugin.json": placesJSON})
	alice.get("/settings/plugins")
	page := alice.get("/item/" + id).Body
	mustContain(t, page, "Special 900 yen")
	mustContain(t, page, "Shibuya")
	mustContain(t, alice.get("/").Body, "/media/place")
}

// KI-5: an export brings the fields along, once.
func TestKindExportAndImport(t *testing.T) {
	a, _ := placesApp(t)
	alice, bob := a.client(), a.client()
	alice.signup("alice")
	u := bob.signup("bob")
	alice.get("/settings/plugins")
	id := alice.place(t)
	for _, day := range []string{"2026-01-02", "2026-01-03"} {
		alice.post("/item/"+id+"/seen", "field_orders", "rows", "field_orders.item", "Special", "field_orders.price", "900", "finished_on", day)
	}
	file := alice.get("/settings/export").Body
	for range 2 {
		if r := bob.importFile("generic_json", "export.json", []byte(file)); r.Code != 303 {
			t.Fatalf("import = %d %s", r.Code, r.Body)
		}
		if errs := waitImports(t, a, u.ID); errs[0] != "" {
			t.Fatalf("import error: %v", errs)
		}
	}
	var n int
	a.st.DB.QueryRow(`SELECT count(*) FROM seen WHERE user_id = ? AND extra LIKE '%"price":"900"%'`, u.ID).Scan(&n)
	if n != 2 {
		t.Fatalf("%d visits after importing twice", n)
	}
}

// KI-6: the API knows the kinds, and takes and gives their fields.
func TestKindInAPI(t *testing.T) {
	a, _ := placesApp(t)
	alice := a.client()
	alice.signup("alice")
	alice.get("/settings/plugins")
	api := newAPI(t, a, alice)
	lots := api.raw("GET", "/lots", "").Body
	for _, w := range []string{`"id":"anime"`, `"id":"place"`, `"plugin":"places"`, `"name":"orders"`, `"columns":[`} {
		mustContain(t, lots, w)
	}
	r := api.raw("POST", "/items/custom", `{"lot":"place","title":"Menya","specifics":{"fields":{"area":"Shibuya","seats":12,"nope":"x","site":"javascript:alert(1)"}}}`)
	var made struct{ ID string }
	if json.Unmarshal([]byte(r.Body), &made); made.ID == "" {
		t.Fatalf("create = %d %s", r.Code, r.Body)
	}
	r = api.raw("POST", "/items/"+made.ID+"/seen", `{"extra":{"fields":{"orders":[{"item":"Special","price":900,"x":1}],"nope":"x"}}}`)
	if r.Code >= 300 {
		t.Fatalf("visit = %d", r.Code)
	}
	got := api.raw("GET", "/items/"+made.ID, "").Body
	for _, w := range []string{"Shibuya", `"seats":"12"`, `"price":"900"`} {
		mustContain(t, got, w)
	}
	for _, w := range []string{"nope", "javascript:", `"x"`} {
		mustNotContain(t, got, w)
	}
	if r := api.raw("POST", "/items/custom", `{"lot":"planet","title":"X"}`); r.Code != 400 {
		t.Fatalf("a kind that is not there = %d", r.Code)
	}
}

// KI-7: the server part of a plugin can be a source of its own kind.
func TestKindWithSource(t *testing.T) {
	a, dir := pluginApp(t)
	t.Cleanup(func() { media.SetKinds(nil) })
	a.srv.Plugins.Runner.Program = plugintest.Program(t)
	t.Cleanup(func() { a.srv.Plugins.Stop("places") })
	writePlugin(t, dir, "places", map[string]string{
		"plugin.json": strings.TrimSuffix(placesJSON, "}") + `,"sources":[{"id":"atlas","name":"Atlas","site":"https://atlas.example","lots":["place"]}]}`,
		"server.js": `ikki.source("atlas", {
			search: () => ({ items: [{ identifier: "node/1", title: "Menya", note: "Shibuya" }, { identifier: "node/2", title: "Menya", note: "Ueno" }] }),
			details: ({ identifier }) => ({ title: "Menya", genres: ["Ramen"], specifics: { fields: { area: "Shibuya", seats: 8, other: "x" } } }),
		});`})
	alice := a.client()
	alice.signup("alice")
	alice.get("/settings/plugins")
	alice.post("/settings/plugins", "plugin", "places")
	mustContain(t, alice.get("/media/place/search").Body, "/settings/plugins/places") // not allowed yet
	if r := alice.post("/settings/plugins/places", "action", "allow"); r.Code != 303 {
		t.Fatalf("allow = %d", r.Code)
	}
	found := alice.get("/media/place/search?q=menya").Body
	mustContain(t, found, "Shibuya")
	mustContain(t, found, "Ueno")
	r := alice.get("/open?lot=place&source=atlas&identifier=node%2F1")
	page := alice.get(r.Location).Body
	mustContain(t, page, "Shibuya")
	mustContain(t, page, "Seats")
	mustContain(t, alice.get("/media/place").Body, "/media/place/search")
}
