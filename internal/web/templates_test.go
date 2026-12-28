package web

import (
	"strings"
	"testing"
)

// The pages share one set of templates, so a name defined twice would show the
// part of one page on another.
func TestTemplateNamesAreUnique(t *testing.T) {
	entries, err := templateFS.ReadDir("templates")
	if err != nil {
		t.Fatal(err)
	}
	where := map[string]string{}
	for _, e := range entries {
		b, _ := templateFS.ReadFile("templates/" + e.Name())
		page := !strings.HasPrefix(e.Name(), "_")
		own := map[string]int{}
		for _, part := range strings.Split(string(b), `{{define "`)[1:] {
			name, _, _ := strings.Cut(part, `"`)
			own[name]++
			if page && (name == "title" || name == "content") {
				continue
			}
			if was := where[name]; was != "" {
				t.Errorf("%q is defined in %s and %s", name, was, e.Name())
			}
			where[name] = e.Name()
		}
		if page && (own["title"] != 1 || own["content"] != 1) {
			t.Errorf("%s defines title %d times and content %d times, want once each", e.Name(), own["title"], own["content"])
		}
	}
}
