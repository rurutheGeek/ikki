package main

import (
	"regexp"
	"strings"
	"testing"
)

// NV-1: the side menu shows what the user chose.
func TestSideMenu(t *testing.T) {
	a := newApp(t)
	c := a.client()
	c.signup("alice")
	nav := func() string {
		return regexp.MustCompile(`(?s)<nav class="nav">.*</nav>`).FindString(c.get("/settings").Body)
	}
	for _, want := range []string{`href="/"`, `href="/genres"`, `href="/media/anime"`, `href="/compare"`} {
		mustContain(t, nav(), want)
	}
	c.post("/settings/preferences", "language", "en", "menu", "calendar", "lots", "manga")
	got := nav()
	for _, want := range []string{`href="/calendar"`, `href="/media/manga"`, `href="/settings"`, `action="/auth/logout"`} {
		mustContain(t, got, want)
	}
	for _, no := range []string{`href="/activity"`, `href="/genres"`, `href="/media/anime"`, `href="/compare"`} {
		mustNotContain(t, got, no)
	}
	if r := c.get("/genres"); r.Code != 200 {
		t.Fatalf("a hidden page = %d", r.Code)
	}

	// with nothing chosen the group headings go too
	c.post("/settings/preferences", "language", "en")
	if strings.Contains(nav(), `class="section"`) {
		t.Error("empty groups keep their heading")
	}

	x := newAPI(t, a, c)
	var me struct {
		Preferences struct {
			Hidden []string `json:"hidden_menu"`
		} `json:"preferences"`
	}
	x.must("PATCH", "/me", obj{"preferences": obj{"hidden_menu": []string{"genres", "nonsense", "settings"}}}, &me, 200)
	if strings.Join(me.Preferences.Hidden, ",") != "genres" {
		t.Fatalf("hidden_menu = %v", me.Preferences.Hidden)
	}
}
