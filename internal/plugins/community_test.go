package plugins

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
)

// SV-14: only usable entries of the list are shown, with whether they are
// installed and whether they need a newer ikki.
func TestCommunity(t *testing.T) {
	answer, status := "", 200
	web := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(status)
		io.WriteString(w, answer)
	}))
	defer web.Close()
	s := newSet(t)
	s.List, s.Files, s.Runner.Version = web.URL, web.URL, "0.1.34"
	answer = `[{"id":"a","name":"A","github":"https://github.com/o/a","ikki":"0.1.34"},
		{"id":"b","name":{"en":"B","ja":"ビー"},"github":"github.com/o/many/tree/main/b","ikki":"0.2"},
		{"id":"a","name":"Again","github":"https://github.com/o/a2"},
		{"id":"evil","name":"E","github":"https://evil.test/o/a"},
		{"id":"script","name":"E","github":"javascript:alert(1)"},
		{"id":"../x","name":"E","github":"https://github.com/o/a"},
		{"id":"nameless","github":"https://github.com/o/a"}, 7, {"id":5}]`
	got, err := s.Community(t.Context())
	if err != nil || len(got) != 2 {
		t.Fatalf("%+v %v", got, err)
	}
	if got[0].TooNew || got[0].Have != nil || !got[1].TooNew || got[1].GitHub != "https://github.com/o/many/tree/main/b" {
		t.Errorf("%+v", got)
	}
	answer = `<html>`
	if _, err := s.Community(t.Context()); err == nil {
		t.Error("no error for something else than a list")
	}
	answer, status = "[]", 500
	if _, err := s.Community(t.Context()); err == nil {
		t.Error("no error for a failure")
	}
	for _, x := range []struct {
		a, b string
		want bool
	}{{"0.1.9", "0.1.10", true}, {"0.1.10", "0.1.9", false}, {"v0.2.0", "0.2", false}, {"1.0", "0.9.9", false}, {"dev", "9", false}, {"0.1", "", false}} {
		if older(x.a, x.b) != x.want {
			t.Errorf("older(%q, %q) = %v", x.a, x.b, !x.want)
		}
	}
}

// SV-15: the version of a listed plugin is what its repository has. A plugin of
// ours is official, whatever its entry says.
func TestListedVersions(t *testing.T) {
	list := `[{"id":"ours","name":"A","github":"https://github.com/ruruthegeek/a"},
		{"id":"theirs","name":"B","author":"rurutheGeek","official":true,"Official":true,"Version":"9","github":"https://github.com/o/many/tree/main/b"},
		{"id":"other","name":"C","github":"https://github.com/rurutheGeek-2/c"},
		{"id":"gone","name":"D","github":"https://github.com/o/d"},
		{"id":"long","name":"E","github":"https://github.com/o/e"}]`
	files := map[string]string{
		"/ruruthegeek/a/HEAD/plugin.json":   `{"id":"ours","version":"1.2.3"}`,
		"/o/many/main/b/plugin.json":        `{"id":"theirs","version":"beta"}`,
		"/rurutheGeek-2/c/HEAD/plugin.json": `{"id":"changed","version":"1"}`,
		"/o/e/HEAD/plugin.json":             `{"id":"long","version":"` + strings.Repeat("1", 41) + `"}`,
		"/list":                             list,
	}
	web := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if files[r.URL.Path] == "" {
			w.WriteHeader(404)
		}
		io.WriteString(w, files[r.URL.Path])
	}))
	defer web.Close()
	s := newSet(t)
	s.List, s.Files = web.URL+"/list", web.URL
	got, err := s.Community(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	var have []string
	for _, x := range got {
		have = append(have, fmt.Sprint(x.ID, " ", x.Version, " ", x.Official))
	}
	want := []string{"ours 1.2.3 true", "theirs beta false", "other  false", "gone  false", "long  false"}
	if !slices.Equal(have, want) {
		t.Errorf("got %q, want %q", have, want)
	}
}
