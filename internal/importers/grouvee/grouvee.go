// Package grouvee imports a Grouvee CSV export.
package grouvee

import (
	"context"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"io"
	"strconv"
	"strings"
	"time"

	"github.com/rurutheGeek/ikki/internal/media"
	"github.com/rurutheGeek/ikki/internal/transfer"
)

type Importer struct{}

func New() *Importer { return &Importer{} }

func (*Importer) Name() string { return "grouvee" }

func (*Importer) Fields() []transfer.Field {
	return []transfer.Field{{Name: "file", Label: "import.field.file", Type: "file", Required: true}}
}

func parseGrouveeDate(s string) *time.Time {
	if s == "None" || s == "" {
		return nil
	}
	if t, err := time.Parse(time.RFC3339, s); err == nil {
		t = t.UTC()
		return &t
	}
	if t, err := time.Parse("2006-01-02", s); err == nil {
		t = t.UTC()
		return &t
	}
	return nil
}

func parseShelves(s string) []transfer.CollectionEntity {
	out := []transfer.CollectionEntity{}
	if s == "" || s == "{}" {
		return out
	}
	trimmed := strings.TrimSpace(s)
	if !strings.HasPrefix(trimmed, "{") {
		return out
	}
	var check map[string]json.RawMessage
	if err := json.Unmarshal([]byte(s), &check); err != nil {
		return out
	}
	dec := json.NewDecoder(strings.NewReader(s))
	if tok, err := dec.Token(); err != nil || tok != json.Delim('{') {
		return out
	}
	for dec.More() {
		keyTok, err := dec.Token()
		if err != nil {
			return []transfer.CollectionEntity{}
		}
		name, ok := keyTok.(string)
		if !ok {
			return []transfer.CollectionEntity{}
		}
		var raw json.RawMessage
		if err := dec.Decode(&raw); err != nil {
			return []transfer.CollectionEntity{}
		}
		collection := name
		switch name {
		case "Played":
			collection = "Completed"
		case "Playing":
			collection = "In Progress"
		case "Wish List":
			collection = "Watchlist"
		}
		out = append(out, transfer.CollectionEntity{CollectionName: collection})
	}
	return out
}

type statusEntry struct {
	date   *string
	status *string
}

func parseStatuses(s string) []statusEntry {
	if s == "" || s == "[]" {
		return nil
	}
	var vals []json.RawMessage
	if err := json.Unmarshal([]byte(s), &vals); err != nil {
		return nil
	}
	var out []statusEntry
	for _, raw := range vals {
		var obj map[string]json.RawMessage
		if err := json.Unmarshal(raw, &obj); err != nil || obj == nil {
			continue
		}
		var st statusEntry
		if v, ok := obj["status"]; ok {
			var text string
			if err := json.Unmarshal(v, &text); err == nil {
				st.status = &text
			}
		}
		if v, ok := obj["date"]; ok {
			var date string
			if err := json.Unmarshal(v, &date); err == nil {
				st.date = &date
			}
		}
		out = append(out, st)
	}
	return out
}

func parseDates(s string) []transfer.Seen {
	out := []transfer.Seen{}
	if s == "" || s == "[]" {
		return out
	}
	var entries []struct {
		SecondsPlayed *int    `json:"seconds_played"`
		DateStarted   *string `json:"date_started"`
		DateFinished  *string `json:"date_finished"`
	}
	if err := json.Unmarshal([]byte(s), &entries); err != nil {
		return out
	}
	for _, entry := range entries {
		if entry.DateFinished == nil && entry.SecondsPlayed == nil {
			continue
		}
		seen := transfer.Seen{ProvidersConsumedOn: []string{"grouvee"}}
		if entry.DateStarted != nil {
			seen.StartedOn = parseGrouveeDate(*entry.DateStarted)
		}
		if entry.DateFinished != nil {
			seen.EndedOn = parseGrouveeDate(*entry.DateFinished)
		}
		out = append(out, seen)
	}
	return out
}

func (i *Importer) Convert(ctx context.Context, _ map[string]string, file io.Reader) (transfer.CompleteExport, error) {
	var out transfer.CompleteExport
	if file == nil {
		return out, fmt.Errorf("no file")
	}
	r := csv.NewReader(file)
	r.FieldsPerRecord = -1
	headers, err := r.Read()
	if err == io.EOF {
		return out, nil
	}
	if err != nil {
		return out, err
	}
	if len(headers) > 0 {
		headers[0] = strings.TrimPrefix(headers[0], "\ufeff")
	}
	idx := map[string]int{}
	for i, h := range headers {
		idx[strings.ToLower(strings.TrimSpace(h))] = i
	}
	required := []string{"id", "name", "dates", "shelves", "statuses"}
	for _, key := range required {
		if _, ok := idx[key]; !ok {
			return out, fmt.Errorf("grouvee: csv missing %s column", key)
		}
	}
	get := func(rec []string, key string) (string, bool) {
		i, ok := idx[key]
		if !ok || i >= len(rec) {
			return "", false
		}
		return rec[i], true
	}
	for {
		rec, err := r.Read()
		if err == io.EOF {
			break
		}
		if err != nil {
			return out, err
		}
		id, ok1 := get(rec, "id")
		_, ok2 := get(rec, "name")
		datesStr, ok3 := get(rec, "dates")
		shelvesStr, ok4 := get(rec, "shelves")
		statusesStr, ok5 := get(rec, "statuses")
		if !(ok1 && ok2 && ok3 && ok4 && ok5) {
			continue
		}
		giantbombID, ok := get(rec, "giantbomb_id")
		if !ok || giantbombID == "" {
			continue
		}

		collections := parseShelves(shelvesStr)
		reviews := []transfer.Rating{}

		for _, st := range parseStatuses(statusesStr) {
			if st.status == nil {
				continue
			}
			text := *st.status
			review := &transfer.Review{Text: &text}
			if st.date != nil {
				review.Date = parseGrouveeDate(*st.date)
			}
			reviews = append(reviews, transfer.Rating{Review: review})
		}

		ratingVal, hasRating := get(rec, "rating")
		hasRating = hasRating && ratingVal != ""
		var rating *float64
		if hasRating {
			v, err := strconv.ParseFloat(strings.TrimSpace(ratingVal), 64)
			if err != nil {
				continue
			}
			r := v * 20
			rating = &r
		}
		reviewVal, hasReview := get(rec, "review")
		hasReview = hasReview && reviewVal != ""
		if hasRating || hasReview {
			item := transfer.Rating{Rating: rating}
			if hasReview {
				text := reviewVal
				item.Review = &transfer.Review{Text: &text}
			}
			reviews = append(reviews, item)
		}

		seen := parseDates(datesStr)
		if len(seen) == 0 {
			completed := false
			for _, c := range collections {
				if c.CollectionName == "Completed" {
					completed = true
					break
				}
			}
			if completed {
				seen = append(seen, transfer.Seen{ProvidersConsumedOn: []string{"grouvee"}})
			}
		}

		out.Metadata = append(out.Metadata, transfer.MetadataItem{
			Lot:         media.VideoGame,
			SourceID:    id,
			Identifier:  "3030-" + giantbombID,
			Source:      media.GiantBomb,
			Reviews:     reviews,
			Collections: collections,
			SeenHistory: seen,
		})
	}
	return out, nil
}
