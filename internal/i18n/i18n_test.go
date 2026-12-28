package i18n

import (
	"regexp"
	"slices"
	"testing"

	"github.com/rurutheGeek/ikki/internal/media"
)

func TestGenreNames(t *testing.T) {
	for _, c := range [][3]string{
		{"ja", "Slice of Life", "日常"}, {"ja", "slice of life", "日常"}, {"ja", "Role-playing (RPG)", "RPG"},
		{"ja", "Not A Known Tag", "Not A Known Tag"}, {"en", "Slice of Life", "Slice of Life"},
	} {
		if got := Genre(c[0], c[1]); got != c[2] {
			t.Errorf("Genre(%q, %q) = %q", c[0], c[1], got)
		}
	}
}

// What a translation can get wrong: a key that does not exist, a value in
// braces that is lost, a missing name. Missing texts are shown in English.
func TestLocales(t *testing.T) {
	values := regexp.MustCompile(`\{\d\}`)
	for _, l := range Languages {
		if catalogs[l.Code]["language.name"] == "" {
			t.Errorf("%s.json has no language.name", l.Code)
		}
		for k, v := range catalogs[l.Code] {
			en, ok := catalogs["en"][k]
			if !ok {
				t.Errorf("%s.json: there is no text %q", l.Code, k)
				continue
			}
			a, b := values.FindAllString(en, -1), values.FindAllString(v, -1)
			slices.Sort(a)
			slices.Sort(b)
			if !slices.Equal(slices.Compact(a), slices.Compact(b)) {
				t.Errorf("%s.json: %s has %v, the English text %v", l.Code, k, b, a)
			}
		}
	}
	if Languages[0].Code != "en" {
		t.Errorf("languages = %v", Languages)
	}
}

// Every state of a production has a name in every language; others stay.
func TestStatus(t *testing.T) {
	for _, from := range []string{media.StatusFinished, media.StatusOngoing, media.StatusUpcoming, media.StatusReleased,
		media.StatusInProduction, media.StatusCancelled, media.StatusHiatus, "ongoing.anime", "ongoing.manga"} {
		for _, l := range Languages {
			if !Has(l.Code, "status."+from) {
				t.Errorf("%s: %s has no name", l.Code, from)
			}
		}
	}
	for from, want := range map[string]string{"FINISHED": "完結", "not_yet_released": "公開前", "Returning Series": "継続中", "Some_thing": "Some thing"} {
		if got := Status("ja", from); got != want {
			t.Errorf("%s = %q, want %q", from, got, want)
		}
	}
}
