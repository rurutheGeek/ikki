package web

import "testing"

func TestMinutesFromInput(t *testing.T) {
	for _, c := range []struct {
		hours, minutes string
		want           int
	}{
		{"4.1", "", 246}, {"4.1時間", "", 246}, {"1,234.5 hours", "", 74070}, {"４．１", "", 246},
		{"12", "30", 750}, {"5.3", "6", 318}, {"12.0", "6", 720}, {"", "90", 90}, {".5", "", 30}, {"", "", 0},
		{"abc", "", 0}, {"-3", "", 0}, {"NaN", "", 0}, {"Inf", "", 0}, {"1e300", "", 0},
	} {
		if got := minutesFromInput(c.hours, c.minutes); got != c.want {
			t.Errorf("%q %q: got %d, want %d", c.hours, c.minutes, got, c.want)
		}
	}
}
