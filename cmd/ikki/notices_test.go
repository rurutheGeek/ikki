package main

import (
	"fmt"
	"strings"
	"testing"

	"github.com/rurutheGeek/ikki/internal/store"
)

// NO-4 to NO-8: the notifications inside ikki, without any platform.
func TestNotices(t *testing.T) {
	a := newApp(t)
	alice, bob, carol := a.client(), a.client(), a.client()
	ua := alice.signup("alice")
	ub := bob.signup("bob")
	uc := carol.signup("carol")
	ctx := t.Context()
	id := alice.open("anime", "1")
	unread := func(u *store.User) int { return a.st.UnreadNotifications(ctx, u.ID) }
	want := func(what string, u *store.User, n int) {
		t.Helper()
		if got := unread(u); got != n {
			t.Errorf("%s: %s has %d unread, want %d", what, u.Name, got, n)
		}
	}
	alice.post("/item/"+id+"/quick", "do", "state", "value", "completed") // alice follows the work

	// NO-4: a review, first the stars, then the text: one notification, new again with the text
	bob.post("/item/"+id+"/quick", "do", "rate", "value", "4")
	want("stars", ua, 1)
	want("own review", ub, 0)
	want("does not follow", uc, 0)
	mustContain(t, alice.get("/").Body, `<span class="n">1</span>`)
	mustNotContain(t, bob.get("/").Body, `<span class="n">`)
	page := alice.get("/notifications").Body
	mustContain(t, page, "bob reviewed Frieren")
	mustContain(t, page, `class="card notice new"`)
	want("list opened", ua, 0)
	mustNotContain(t, page, `<span class="n">`)
	mustNotContain(t, alice.get("/notifications").Body, `class="card notice new"`)
	bob.post("/review", "own", "1", "entity_id", id, "text", "a quiet trip", "visibility", "public")
	want("text", ua, 1)
	bob.post("/review", "own", "1", "entity_id", id, "text", "a quiet, long trip", "visibility", "public")
	if ns, _ := a.st.Notifications(ctx, ua.ID, 50, 0); len(ns) != 1 {
		t.Errorf("%d notifications of one review", len(ns))
	}

	// NO-5: the page of the work reads what is about it
	alice.get("/item/" + id)
	want("page opened", ua, 0)

	// NO-6: replies reach the author and those who replied before, never the writer
	rv, err := a.st.RatedReview(ctx, ub.ID, id)
	if err != nil || rv == nil {
		t.Fatal(err)
	}
	reply := func(c *client, text string) { c.post("/review/"+rv.ID+"/comment", "text", text) }
	reply(alice, "so true")
	want("first reply", ub, 1)
	want("first reply", ua, 0)
	page = bob.get("/notifications").Body
	mustContain(t, page, "alice replied to your review of Frieren")
	mustContain(t, page, `<span class="reply">so true</span>`)
	mustContain(t, page, `href="/item/`+id+`#review-`+rv.ID+`"`)
	reply(bob, "right?")
	want("answer", ua, 1)
	want("answer", ub, 0)
	mustContain(t, alice.get("/notifications").Body, "bob replied to a review of Frieren")
	reply(carol, "me too")
	want("third", ua, 1)
	want("third", ub, 1)
	want("third", uc, 0)

	// NO-7: what was deleted or made private is gone from the list
	var com string
	a.st.DB.QueryRow(`SELECT id FROM review_comment WHERE text = 'me too'`).Scan(&com)
	carol.post("/comment/" + com + "/delete")
	want("reply deleted", ua, 0)
	want("reply deleted", ub, 0)
	bob.post("/review", "own", "1", "entity_id", id, "text", "a quiet, long trip", "visibility", "private")
	mustNotContain(t, alice.get("/notifications").Body, "Frieren")
	mustContain(t, bob.get("/notifications").Body, "so true")
	bob.post("/review", "own", "1", "entity_id", id, "text", "a quiet, long trip", "visibility", "public", "is_spoiler", "on")
	want("public again", ua, 1)
	mustNotContain(t, bob.get("/notifications").Body, "so true") // the reply may give it away
	bob.post("/review/" + rv.ID + "/delete")
	want("review deleted", ua, 0)
	mustContain(t, alice.get("/notifications").Body, "No notifications.")

	// NO-8: turned off in the settings, and only the newest are kept
	alice.post("/settings/preferences", "language", "en", "n_review_reply", "on")
	bob.post("/item/"+id+"/quick", "do", "rate", "value", "4")
	want("turned off", ua, 0)
	for i := range 230 {
		a.srv.Notifier.ToUser(ctx, ua.ID, store.Notification{Kind: store.NotifyReminder, Message: fmt.Sprint("note ", i)})
	}
	mustContain(t, alice.get("/").Body, `<span class="n">99+</span>`)
	x := newAPI(t, a, alice)
	var got struct {
		Unread int
		Items  []struct {
			Message, Kind, Path string
			Read                bool
		}
	}
	x.must("GET", "/notifications?limit=200", nil, &got, 200)
	if got.Unread != 200 || len(got.Items) != 200 || got.Items[0].Message != "note 229" || got.Items[0].Read {
		t.Errorf("api: %d unread, %d items", got.Unread, len(got.Items))
	}
	x.must("POST", "/notifications/read", nil, nil, 204)
	want("read by the api", ua, 0)
	mustContain(t, alice.get("/notifications?page=2").Body, `rel="prev"`)
	if b := a.client().get("/notifications").Body; strings.Contains(b, "note ") {
		t.Error("notifications without signing in")
	}
}
