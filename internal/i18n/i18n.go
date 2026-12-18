// Package i18n holds the UI strings. Keys missing in a language fall back to English.
package i18n

import (
	"embed"
	"encoding/json"
	"fmt"
	"strings"
)

//go:embed locales/*.json
var files embed.FS

var catalogs = map[string]map[string]string{}

// Languages lists available languages: code -> native name.
var Languages = []struct{ Code, Name string }{{"en", "English"}, {"ja", "日本語"}}

func init() {
	for _, l := range Languages {
		b, err := files.ReadFile("locales/" + l.Code + ".json")
		if err != nil {
			panic(err)
		}
		m := map[string]string{}
		if err := json.Unmarshal(b, &m); err != nil {
			panic(fmt.Sprintf("locale %s: %v", l.Code, err))
		}
		catalogs[l.Code] = m
	}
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

// T translates key. Args fill {0}, {1}, ...
// OnMissing, when set (by tests), is told about keys no catalog has.
var OnMissing func(key string)

func T(lang, key string, args ...any) string {
	s, ok := catalogs[lang][key]
	if !ok {
		s, ok = catalogs["en"][key]
		if !ok {
			if OnMissing != nil {
				OnMissing(key)
			}
			s = key
		}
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
