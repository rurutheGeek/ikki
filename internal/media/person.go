package media

import "time"

// NewWorkProvider is a provider that tells which works of a person or a
// company are new, so that they can be followed.
type NewWorkProvider interface {
	PersonProvider
	TellsNewWorks() bool
}

// newFor is how long a work counts as new after its release: some are only
// listed when they are out.
const newFor = 90 * 24 * time.Hour

// New reports whether a work is to come or has just come out.
func (w PersonWork) New(now time.Time) bool {
	if w.Minor {
		return false
	}
	if w.Upcoming {
		return true
	}
	since := now.Add(-newFor).Format("2006-01-02")
	if len(w.Release) < len("2006-01") { // a year alone can be long over
		return len(w.Release) == 4 && w.Release > now.Format("2006")
	}
	return w.Release >= since[:min(len(w.Release), len(since))]
}
