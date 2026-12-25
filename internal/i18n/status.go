package i18n

import "strings"

// statuses maps what the sources call the state of a production to the keys of
// the catalogs.
var statuses = map[string]string{
	"finished": "finished", "finished airing": "finished", "complete": "finished", "completed": "finished", "ended": "finished",
	"releasing": "ongoing", "ongoing": "ongoing", "continuing": "ongoing", "returning series": "ongoing", "currently airing": "ongoing", "currently publishing": "ongoing",
	"not yet released": "upcoming", "not yet aired": "upcoming", "not yet published": "upcoming", "unreleased": "upcoming", "upcoming": "upcoming",
	"released":      "released",
	"in production": "in_production", "in development": "in_production", "post production": "in_production", "planned": "in_production", "pilot": "in_production", "rumored": "in_production",
	"cancelled": "cancelled", "canceled": "cancelled", "discontinued": "cancelled",
	"hiatus": "hiatus", "on hiatus": "hiatus",
}

// Status returns the state of a production in lang; one that is not known
// stays as the source gave it.
func Status(lang, s string) string {
	words := strings.ReplaceAll(s, "_", " ")
	if key, ok := statuses[strings.ToLower(words)]; ok {
		return T(lang, "status."+key)
	}
	return words
}
