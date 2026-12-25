package transfer

import (
	"encoding/json"
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"
)

// Ryot writes its decimal numbers (ratings, progress, chapter numbers, ranks)
// as JSON strings such as "80.5". These readers accept strings and plain
// numbers. ikki writes plain numbers, which Ryot also reads.
//
// Two things differ between the files of the two: Ryot lists a history newest
// first and counts the time spent in seconds, ikki lists it oldest first and
// used to write minutes. Being a string or a number tells them apart.

type decimal struct {
	v      *float64
	quoted bool
}

func (d *decimal) UnmarshalJSON(b []byte) error {
	s := strings.TrimSpace(string(b))
	if s == "null" {
		return nil
	}
	d.quoted = strings.HasPrefix(s, `"`)
	s = strings.Trim(s, `"`)
	if s == "" {
		return nil
	}
	f, err := strconv.ParseFloat(s, 64)
	if err != nil || math.IsNaN(f) || math.IsInf(f, 0) {
		return fmt.Errorf("not a number: %s", b)
	}
	d.v = &f
	return nil
}

func (s *Seen) UnmarshalJSON(b []byte) error {
	type plain Seen
	var aux struct {
		*plain
		Progress           decimal `json:"progress"`
		MangaChapterNumber decimal `json:"manga_chapter_number"`
		ManualTimeSpent    decimal `json:"manual_time_spent"`
	}
	aux.plain = (*plain)(s)
	if err := json.Unmarshal(b, &aux); err != nil {
		return err
	}
	s.Progress, s.MangaChapterNumber, s.ManualTimeSpent = aux.Progress.v, aux.MangaChapterNumber.v, aux.ManualTimeSpent.v
	if s.ManualTimeSpent != nil && aux.ManualTimeSpent.quoted {
		*s.ManualTimeSpent /= 60
	}
	s.newestFirst = aux.Progress.quoted
	return nil
}

// MarshalJSON writes the time spent the way Ryot does.
func (s Seen) MarshalJSON() ([]byte, error) {
	type plain Seen
	out := struct {
		plain
		ManualTimeSpent string `json:"manual_time_spent,omitempty"`
	}{plain: plain(s)}
	if s.ManualTimeSpent != nil {
		out.ManualTimeSpent = strconv.FormatFloat(math.Round(*s.ManualTimeSpent*60), 'f', -1, 64)
	}
	return json.Marshal(out)
}

// UnmarshalJSON puts the history in the order it happened, so that the entry
// added last is the current one.
func (m *MetadataItem) UnmarshalJSON(b []byte) error {
	type plain MetadataItem
	if err := json.Unmarshal(b, (*plain)(m)); err != nil {
		return err
	}
	if len(m.SeenHistory) > 0 && m.SeenHistory[0].newestFirst {
		slices.Reverse(m.SeenHistory)
	}
	return nil
}

func (r *Rating) UnmarshalJSON(b []byte) error {
	type plain Rating
	var aux struct {
		*plain
		Rating             decimal `json:"rating"`
		MangaChapterNumber decimal `json:"manga_chapter_number"`
	}
	aux.plain = (*plain)(r)
	if err := json.Unmarshal(b, &aux); err != nil {
		return err
	}
	r.Rating, r.MangaChapterNumber = aux.Rating.v, aux.MangaChapterNumber.v
	return nil
}

func (c *CollectionEntity) UnmarshalJSON(b []byte) error {
	type plain CollectionEntity
	var aux struct {
		*plain
		Rank decimal `json:"rank"`
	}
	aux.plain = (*plain)(c)
	if err := json.Unmarshal(b, &aux); err != nil {
		return err
	}
	if aux.Rank.v != nil {
		c.Rank = *aux.Rank.v
	}
	return nil
}
