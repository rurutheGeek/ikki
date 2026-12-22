package main

import (
	"encoding/json"
	"net/http"
	"testing"
)

// IC-1: every icon the pages and the manifest name is served.
func TestIconsAreServed(t *testing.T) {
	a := newApp(t)
	c := a.client()
	var m struct {
		Icons []struct{ Src string }
	}
	if err := json.Unmarshal([]byte(c.get("/manifest.webmanifest").Body), &m); err != nil || len(m.Icons) != 4 {
		t.Fatalf("manifest: %v, %d icons", err, len(m.Icons))
	}
	paths := []string{"/static/apple-touch-icon.png", "/static/icon.svg"}
	for _, i := range m.Icons {
		paths = append(paths, i.Src)
	}
	for _, p := range paths {
		if r := c.get(p); r.Code != http.StatusOK || len(r.Body) < 200 {
			t.Errorf("%s = %d", p, r.Code)
		}
	}
	mustContain(t, c.get("/auth/signup").Body, `rel="apple-touch-icon"`)
}
