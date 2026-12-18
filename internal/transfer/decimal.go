package transfer

import (
	"encoding/json"
	"fmt"
	"math"
	"strconv"
	"strings"
)

// Ryot writes its decimal numbers (ratings, progress, chapter numbers, ranks)
// as JSON strings such as "80.5". These readers accept strings and plain
// numbers. ikki writes plain numbers, which Ryot also reads.

type decimal struct{ v *float64 }

func (d *decimal) UnmarshalJSON(b []byte) error {
	s := strings.TrimSpace(string(b))
	if s == "null" {
		return nil
	}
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
