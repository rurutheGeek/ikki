package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/rurutheGeek/ikki/internal/config"
	"github.com/rurutheGeek/ikki/internal/translate"
)

// TR-1: translation is off until an admin turns it on; only then do readers
// of Japanese see a translated description (with the original folded away),
// and turning it off hides translations again and stops the worker.
func TestTranslationSwitch(t *testing.T) {
	// never reach Hugging Face from tests
	hf := httptest.NewServer(http.NotFoundHandler())
	defer hf.Close()
	old := translate.ModelSource
	translate.ModelSource = hf.URL
	defer func() { translate.ModelSource = old }()

	a := newApp(t)
	admin, reader := a.client(), a.client()
	admin.signup("alice")
	reader.signup("bob")
	ad, rd := newAPI(t, a, admin), newAPI(t, a, reader)
	rd.must("PATCH", "/me", obj{"preferences": obj{"language": "ja"}}, nil, 200)
	var made struct{ ID string }
	ad.must("POST", "/items/custom", obj{"lot": "manga", "title": "X", "description": "A lawyer who defends anyone."}, &made, 201)
	mid := made.ID
	if err := a.st.SaveTranslation(context.Background(), mid, "ja", "A lawyer who defends anyone.", "日本語のあらすじ"); err != nil {
		t.Fatal(err)
	}

	var st struct {
		Enabled bool
		State   string
	}
	rd.must("GET", "/translation", nil, &st, 200)
	if st.Enabled || st.State != "off" {
		t.Fatalf("default = %+v", st)
	}
	if p := reader.get("/item/" + mid); strings.Contains(p.Body, "日本語のあらすじ") {
		t.Fatal("a translation shows while translation is off")
	}
	if code := rd.call("PATCH", "/translation", obj{"enabled": true}, nil); code != 403 {
		t.Fatalf("non-admin switch = %d", code)
	}
	if r := reader.post("/settings/translation", "enabled", "on"); r.Code != 403 && r.Code != 404 {
		t.Fatalf("non-admin page = %d", r.Code)
	}
	if on, _ := a.st.TranslationEnabled(context.Background()); on {
		t.Fatal("a non-admin turned translation on")
	}

	if r := admin.post("/settings/translation", "enabled", "on"); r.Code != http.StatusSeeOther {
		t.Fatalf("admin switch = %d", r.Code)
	}
	p := reader.get("/item/" + mid)
	if !strings.Contains(p.Body, "日本語のあらすじ") || !strings.Contains(p.Body, "<details") {
		t.Fatal("the reader of Japanese does not see the translation")
	}
	if p := admin.get("/item/" + mid); strings.Contains(p.Body, "日本語のあらすじ") {
		t.Fatal("a reader of English sees the Japanese text")
	}
	var item struct {
		Translations map[string]string
	}
	ad.must("GET", "/items/"+mid, nil, &item, 200)
	if item.Translations["ja"] != "日本語のあらすじ" {
		t.Fatalf("api translations = %v", item.Translations)
	}

	// turn it off through the API: translations disappear, the worker ends
	ad.must("PATCH", "/translation", obj{"enabled": false}, &st, 200)
	var after struct {
		Translations map[string]string
	}
	ad.must("GET", "/items/"+mid, nil, &after, 200)
	if len(after.Translations) != 0 {
		t.Fatalf("translations while off = %v", after.Translations)
	}
	deadline := time.Now().Add(2 * time.Second)
	for a.srv.Translator.Status().State != translate.StateOff {
		if time.Now().After(deadline) {
			t.Fatalf("state after turning off = %s", a.srv.Translator.Status().State)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// MT-2: IKKI_TRANSLATION fixes the switch; the page and the API cannot change it.
func TestTranslationFixedByConfig(t *testing.T) {
	hf := httptest.NewServer(http.NotFoundHandler())
	defer hf.Close()
	old := translate.ModelSource
	translate.ModelSource = hf.URL
	defer func() { translate.ModelSource = old }()

	a := newApp(t, func(c *config.Config) { c.Translation = "on" })
	admin := a.client()
	admin.signup("alice")
	ad := newAPI(t, a, admin)
	var st struct{ Enabled, Fixed bool }
	ad.must("GET", "/translation", nil, &st, 200)
	if !st.Enabled || !st.Fixed {
		t.Fatalf("fixed on = %+v", st)
	}
	if code := ad.call("PATCH", "/translation", obj{"enabled": false}, nil); code != 409 {
		t.Fatalf("PATCH while fixed = %d", code)
	}
	if r := admin.post("/settings/translation"); r.Code != 409 {
		t.Fatalf("page while fixed = %d", r.Code)
	}
	if p := admin.get("/settings/translation"); !strings.Contains(p.Body, "disabled") {
		t.Fatal("the switch is not locked on the page")
	}
}
