package i18n

import "testing"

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
