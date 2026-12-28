package i18n

import "github.com/rurutheGeek/ikki/internal/media"

// Status returns the state of a production in lang; one that is not known
// stays as the source gave it.
func Status(lang, s string) string {
	if key := media.Status(s); key != "" {
		return T(lang, "status."+key)
	}
	return media.StatusWords(s)
}
