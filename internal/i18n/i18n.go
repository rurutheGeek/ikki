// Package i18n holds the UI strings. Keys missing in a language fall back to English.
package i18n

import (
	"embed"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strings"
	"sync/atomic"
)

//go:embed locales/*.json
var files embed.FS

var catalogs = map[string]map[string]string{}

type Language struct{ Code, Name string }

// Languages are the languages of the interface, English first: every file of
// locales is one. Its "language.name" is what the language calls itself.
var Languages []Language

func init() {
	list, err := files.ReadDir("locales")
	if err != nil {
		panic(err)
	}
	for _, f := range list {
		code := strings.TrimSuffix(f.Name(), ".json")
		b, err := files.ReadFile("locales/" + f.Name())
		if err != nil {
			panic(err)
		}
		m := map[string]string{}
		if err := json.Unmarshal(b, &m); err != nil {
			panic(fmt.Sprintf("locale %s: %v", code, err))
		}
		catalogs[code] = m
		name := m["language.name"]
		if name == "" {
			name = code
		}
		Languages = append(Languages, Language{code, name})
	}
	slices.SortStableFunc(Languages, func(a, b Language) int {
		if (a.Code == "en") != (b.Code == "en") {
			if a.Code == "en" {
				return -1
			}
			return 1
		}
		return 0
	})
}

// Normalize maps an Accept-Language value or code to a supported language.
func Normalize(s, def string) string {
	for _, part := range strings.Split(s, ",") {
		code := strings.ToLower(strings.TrimSpace(strings.SplitN(part, ";", 2)[0]))
		code = strings.SplitN(code, "-", 2)[0]
		if _, ok := catalogs[code]; ok {
			return code
		}
	}
	if _, ok := catalogs[def]; ok {
		return def
	}
	return "en"
}

// added holds the texts of plugins: key -> language -> text.
var added atomic.Pointer[map[string]map[string]string]

// SetAdded replaces the texts of plugins.
func SetAdded(m map[string]map[string]string) { added.Store(&m) }

func find(lang, key string) (string, bool) {
	if s, ok := catalogs[lang][key]; ok {
		return s, true
	}
	if s, ok := catalogs["en"][key]; ok {
		return s, true
	}
	if m := added.Load(); m != nil {
		texts := (*m)[key]
		for _, l := range []string{lang, "en"} {
			if t, ok := texts[l]; ok {
				return t, true
			}
		}
		for _, l := range slices.Sorted(maps.Keys(texts)) {
			return texts[l], true
		}
	}
	return "", false
}

// WordKey is where a plugin puts what a kind of works calls key.
func WordKey(lot, key string) string { return "word." + lot + "." + key }

// Word is T, with the word a kind of works has of its own when there is one.
func Word(lang, lot, key string, args ...any) string {
	if k := WordKey(lot, key); lot != "" {
		if _, ok := find(lang, k); ok {
			key = k
		}
	}
	return T(lang, key, args...)
}

// Name is the text of prefix+id, or the id itself: a source or integration
// stays in the data when the plugin it came from is gone.
func Name(lang, prefix, id string) string {
	if s, ok := find(lang, prefix+id); ok {
		return s
	}
	return id
}

// OnMissing, when set (by tests), is told about keys no catalog has.
var OnMissing func(key string)

// T translates key. Args fill {0}, {1}, ...
func T(lang, key string, args ...any) string {
	s, ok := find(lang, key)
	if !ok {
		if OnMissing != nil {
			OnMissing(key)
		}
		s = key
	}
	for i, a := range args {
		s = strings.ReplaceAll(s, fmt.Sprintf("{%d}", i), fmt.Sprint(a))
	}
	return s
}

// Keys returns all English keys (used by tests to check other catalogs).
func Keys() []string {
	var out []string
	for k := range catalogs["en"] {
		out = append(out, k)
	}
	return out
}

// Has reports whether lang defines key.
func Has(lang, key string) bool {
	_, ok := catalogs[lang][key]
	return ok
}
