package main

import (
	"html"
	"net/http"
	"strings"
	"testing"
)

// ME-1: a memo is seen by its writer only.
func TestMemoIsPrivate(t *testing.T) {
	a := newApp(t)
	alice, bob := a.client(), a.client()
	alice.signup("alice")
	bob.signup("bob")
	mid := alice.open("anime", "1")
	alice.post("/item/"+mid+"/seen", "state", "in_progress", "episode", "3")
	alice.post("/review", "entity_id", mid, "rating", "4", "text", "PUBLIC-TEXT", "visibility", "public")
	alice.post("/item/"+mid+"/memo", "memo", "SECRET-MEMO <b>")

	mine := alice.get("/item/" + mid).Body
	mustContain(t, mine, "SECRET-MEMO &lt;b&gt;</textarea>")
	mustContain(t, alice.get("/media/anime").Body, `title="SECRET-MEMO &lt;b&gt;"`)
	mustContain(t, alice.get("/").Body, "SECRET-MEMO")
	mustContain(t, alice.get("/item/"+mid+"/quick").Body, "SECRET-MEMO")
	btok := bearer(t, bob)
	mustContain(t, apiGet(t, a, bearer(t, alice), "/api/v1/items/"+mid), "SECRET-MEMO")

	bob.post("/item/"+mid+"/seen", "state", "completed")
	alice.post("/settings/sharing", "action", "create_link", "name", "friends")
	link := regexpFind(alice.get("/settings/sharing").Body, `/share/[A-Za-z0-9_-]+`)
	share := a.client().get(link).Body
	mustContain(t, share, "PUBLIC-TEXT")
	for name, body := range map[string]string{
		"share": share, "item page": bob.get("/item/" + mid).Body, "list": bob.get("/media/anime").Body,
		"menu": bob.get("/item/" + mid + "/quick").Body, "activity": bob.get("/activity").Body,
		"api item": apiGet(t, a, btok, "/api/v1/items/"+mid), "api media": apiGet(t, a, btok, "/api/v1/media?lot=anime"),
		"export": bob.get("/settings/export").Body,
	} {
		if strings.Contains(body, "SECRET-MEMO") {
			t.Errorf("%s shows alice's memo", name)
		}
	}
}

// ME-2, ME-3: writing, clearing, undoing, deleting the work, API.
func TestMemoLifecycle(t *testing.T) {
	a := newApp(t)
	c := a.client()
	u := c.signup("alice")
	mid := c.open("anime", "1")
	memo := func() string { return a.st.Memo(t.Context(), u.ID, mid) }
	path := "/item/" + mid + "/quick"

	// a memo alone puts the work in the library and marks its card
	body := c.post(path, "do", "memo", "value", "  chapter 3\r\nboss  ").Body
	if memo() != "chapter 3\nboss" {
		t.Fatalf("memo = %q", memo())
	}
	mustContain(t, body, `class="bl pill"`)
	token := html.UnescapeString(undoRe.FindStringSubmatch(body)[1])
	c.post(path, "do", "undo", "token", token)
	if memo() != "" {
		t.Fatalf("after undo: %q", memo())
	}
	var n int
	a.st.DB.QueryRow(`SELECT count(*) FROM user_to_entity WHERE user_id = ?`, u.ID).Scan(&n)
	if n != 0 {
		t.Fatal("an undone memo left the work in the library")
	}

	c.post("/item/"+mid+"/memo", "memo", "first")
	c.post("/item/"+mid+"/memo", "memo", strings.Repeat("あ", 5001))
	if memo() != "first" {
		t.Fatal("a too long memo replaced the old one")
	}
	x := newAPI(t, a, c)
	x.must("PUT", "/items/"+mid+"/memo", obj{"text": strings.Repeat("あ", 5000)}, nil, 200)
	x.must("PUT", "/items/"+mid+"/memo", obj{}, nil, 400)
	x.must("PUT", "/items/"+mid+"/memo", obj{"text": "kept"}, nil, 200)
	x.must("PUT", "/items/nope/memo", obj{"text": "x"}, nil, 404)

	// export and import
	other := a.client()
	ub := other.signup("bob")
	if r := other.importFile("generic_json", "export.json", []byte(c.get("/settings/export").Body)); r.Code != http.StatusSeeOther {
		t.Fatalf("import = %d", r.Code)
	}
	if errs := waitImports(t, a, ub.ID); errs[0] != "" {
		t.Fatalf("import error: %v", errs)
	}
	if got := a.st.Memo(t.Context(), ub.ID, mid); got != "kept" {
		t.Fatalf("imported memo = %q", got)
	}

	c.post("/item/"+mid+"/memo", "memo", "")
	mustNotContain(t, c.get("/media/anime").Body, `class="bl pill"`)
	c.post("/item/"+mid+"/memo", "memo", "again")
	c.post("/item/" + mid + "/delete")
	if memo() != "" {
		t.Fatal("deleting the work kept the memo")
	}
}
