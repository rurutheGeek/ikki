package web

import (
	"fmt"
	"testing"

	"github.com/rurutheGeek/ikki/internal/i18n"
	"github.com/rurutheGeek/ikki/internal/store"
)

func TestRatingScales(t *testing.T) {
	cases := []struct {
		scale store.ReviewScale
		in    string
		want  float64
		shown string
	}{
		{store.OutOfFive, "4", 80, "4/5"},
		{store.OutOfFive, "4.5", 90, "4.5/5"},
		{store.OutOfTen, "7.5", 75, "7.5/10"},
		{store.OutOfHundred, "63", 63, "63%"},
		{store.ThreePointSmiley, "3", 100, "😀"},
	}
	for _, c := range cases {
		v := RatingFromInput(c.scale, c.in)
		if v == nil || *v != c.want {
			t.Errorf("%s %s: got %v want %v", c.scale, c.in, v, c.want)
			continue
		}
		if got := formatRating(c.scale, v); got != c.shown {
			t.Errorf("%s: shown %q want %q", c.scale, got, c.shown)
		}
	}
}

func TestJapaneseHasAllKeys(t *testing.T) {
	for _, k := range i18n.Keys() {
		if !i18n.Has("ja", k) {
			t.Errorf("ja missing %s", k)
		}
	}
}

// The pager always reaches the first and last page, and keeps its width.
func TestPageNumbers(t *testing.T) {
	for _, c := range []struct {
		page, pages int
		want        string
	}{
		{1, 2, "[1 2]"},
		{3, 7, "[1 2 3 4 5 6 7]"},
		{1, 8, "[1 2 3 4 5 0 8]"},
		{4, 8, "[1 2 3 4 5 0 8]"},
		{5, 8, "[1 0 4 5 6 7 8]"},
		{5, 14, "[1 0 4 5 6 0 14]"},
		{11, 14, "[1 0 10 11 12 13 14]"},
		{14, 14, "[1 0 10 11 12 13 14]"},
	} {
		if got := fmt.Sprint(pageNumbers(c.page, c.pages)); got != c.want {
			t.Errorf("page %d of %d = %s, want %s", c.page, c.pages, got, c.want)
		}
	}
}
