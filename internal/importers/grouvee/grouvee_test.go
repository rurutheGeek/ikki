package grouvee

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/rurutheGeek/ikki/internal/media"
)

const sampleCSV = `id,name,dates,shelves,statuses,review,rating,giantbomb_id
100,Chrono Trigger,"[{""seconds_played"":3600,""date_started"":""2020-01-02"",""date_finished"":""2020-02-03""}]","{""Played"":{},""Wish List"":{}}","[{""status"":""Loved it"",""date"":""2020-02-04""}]",A timeless classic,5,12345
101,Some Game,"[]","{""Played"":{}}","[]",,,67890
102,No Giantbomb,"[]","{""Playing"":{}}","[]",,,`

func TestConvert(t *testing.T) {
	imp := New()
	if imp.Name() != "grouvee" {
		t.Fatalf("name = %q", imp.Name())
	}
	out, err := imp.Convert(context.Background(), nil, strings.NewReader(sampleCSV))
	if err != nil {
		t.Fatal(err)
	}
	if len(out.Metadata) != 2 {
		t.Fatalf("metadata = %d", len(out.Metadata))
	}
	m := out.Metadata[0]
	if m.Lot != media.VideoGame || m.Source != media.GiantBomb || m.Identifier != "3030-12345" || m.SourceID != "100" {
		t.Fatalf("unexpected item: %+v", m)
	}
	if len(m.Collections) != 2 || m.Collections[0].CollectionName != "Completed" || m.Collections[1].CollectionName != "Watchlist" {
		t.Fatalf("collections = %+v", m.Collections)
	}
	if len(m.SeenHistory) != 1 {
		t.Fatalf("seen = %d", len(m.SeenHistory))
	}
	s := m.SeenHistory[0]
	if s.StartedOn == nil || !s.StartedOn.Equal(time.Date(2020, 1, 2, 0, 0, 0, 0, time.UTC)) {
		t.Fatalf("started = %v", s.StartedOn)
	}
	if s.EndedOn == nil || !s.EndedOn.Equal(time.Date(2020, 2, 3, 0, 0, 0, 0, time.UTC)) {
		t.Fatalf("ended = %v", s.EndedOn)
	}
	if len(s.ProvidersConsumedOn) != 1 || s.ProvidersConsumedOn[0] != "grouvee" {
		t.Fatalf("providers = %+v", s.ProvidersConsumedOn)
	}
	if len(m.Reviews) != 2 {
		t.Fatalf("reviews = %d", len(m.Reviews))
	}
	if m.Reviews[0].Rating != nil || m.Reviews[0].Review == nil || *m.Reviews[0].Review.Text != "Loved it" {
		t.Fatalf("status review = %+v", m.Reviews[0])
	}
	if m.Reviews[0].Review.Date == nil || !m.Reviews[0].Review.Date.Equal(time.Date(2020, 2, 4, 0, 0, 0, 0, time.UTC)) {
		t.Fatalf("status date = %v", m.Reviews[0].Review.Date)
	}
	if m.Reviews[1].Rating == nil || *m.Reviews[1].Rating != 100 {
		t.Fatalf("rating = %+v", m.Reviews[1])
	}
	if m.Reviews[1].Review == nil || *m.Reviews[1].Review.Text != "A timeless classic" {
		t.Fatalf("review text = %+v", m.Reviews[1])
	}

	m2 := out.Metadata[1]
	if m2.Identifier != "3030-67890" || len(m2.SeenHistory) != 1 {
		t.Fatalf("second item = %+v", m2)
	}
	if len(m2.Reviews) != 0 {
		t.Fatalf("second reviews = %+v", m2.Reviews)
	}
}
