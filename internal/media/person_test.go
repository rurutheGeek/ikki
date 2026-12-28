package media

import (
	"testing"
	"time"
)

func TestNewWork(t *testing.T) {
	now := time.Date(2026, 12, 28, 12, 0, 0, 0, time.UTC)
	for _, c := range []struct {
		w    PersonWork
		want bool
	}{
		{PersonWork{Release: "2027-03-18"}, true},
		{PersonWork{Release: "2026-12-28"}, true},
		{PersonWork{Release: "2026-11-01"}, true}, // only listed when it was out
		{PersonWork{Release: "2026-09-01"}, false},
		{PersonWork{Release: "2026-10"}, true},
		{PersonWork{Release: "2026-08"}, false},
		{PersonWork{Release: "2027"}, true},
		{PersonWork{Release: "2026"}, false}, // can be January
		{PersonWork{Release: "1998"}, false},
		{PersonWork{}, false}, // old works without a date are added all the time
		{PersonWork{Upcoming: true}, true},
		{PersonWork{Release: "2027-03-18", Minor: true}, false},
		{PersonWork{Upcoming: true, Minor: true}, false},
	} {
		if got := c.w.New(now); got != c.want {
			t.Errorf("%+v = %v", c.w, got)
		}
	}
}
