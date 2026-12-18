package anilist

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/rurutheGeek/ikki/internal/media"
)

const sample = `{
  "user": {
    "custom_lists": {
      "anime": ["Favorites", "Shounen"],
      "manga": ["Manga List"]
    }
  },
  "lists": [
    {
      "id": 1001,
      "progress": 2,
      "score": 85,
      "series_id": 21,
      "series_type": 0,
      "progress_volume": 0,
      "notes": "Great show",
      "updated_at": "2020-05-01 10:20:30",
      "custom_lists": "[0, 1]"
    },
    {
      "id": 1002,
      "progress": 0,
      "score": "0",
      "series_id": 30002,
      "series_type": 1,
      "progress_volume": 3,
      "notes": null,
      "updated_at": null,
      "custom_lists": "[0]"
    }
  ],
  "reviews": [
    {
      "id": 5001,
      "private": 1,
      "text": "Really good",
      "series_id": 21,
      "score": 90,
      "summary": "Summary",
      "series_type": 0,
      "updated_at": "2020-05-02 08:00:00"
    }
  ],
  "favourites": [
    {"favourite_id": 21, "favourite_type": 1},
    {"favourite_id": 30002, "favourite_type": 0}
  ]
}`

func TestConvert(t *testing.T) {
	imp := New()
	if imp.Name() != "anilist" {
		t.Fatalf("name = %q", imp.Name())
	}
	out, err := imp.Convert(context.Background(), nil, strings.NewReader(sample))
	if err != nil {
		t.Fatal(err)
	}
	if len(out.Metadata) != 5 {
		t.Fatalf("metadata = %d, want 5", len(out.Metadata))
	}
	a := out.Metadata[0]
	if a.Lot != media.Anime || a.Source != media.AniList || a.Identifier != "21" || a.SourceID != "1001" {
		t.Fatalf("unexpected item: %+v", a)
	}
	if len(a.SeenHistory) != 2 {
		t.Fatalf("seen = %d", len(a.SeenHistory))
	}
	if a.SeenHistory[0].AnimeEpisodeNumber == nil || *a.SeenHistory[0].AnimeEpisodeNumber != 1 {
		t.Fatalf("episode = %+v", a.SeenHistory[0])
	}
	wantEnd, _ := time.Parse("2006-01-02 15:04:05", "2020-05-01 10:20:30")
	if a.SeenHistory[0].EndedOn == nil || !a.SeenHistory[0].EndedOn.Equal(wantEnd) {
		t.Fatalf("ended = %+v", a.SeenHistory[0].EndedOn)
	}
	if len(a.Collections) != 2 || a.Collections[0].CollectionName != "Favorites" || a.Collections[1].CollectionName != "Shounen" {
		t.Fatalf("collections = %+v", a.Collections)
	}
	if len(a.Reviews) != 1 || a.Reviews[0].Rating == nil || *a.Reviews[0].Rating != 85 || a.Reviews[0].Review == nil || *a.Reviews[0].Review.Text != "Great show" {
		t.Fatalf("review = %+v", a.Reviews)
	}

	b := out.Metadata[1]
	if b.Lot != media.Manga || b.Identifier != "30002" {
		t.Fatalf("manga item = %+v", b)
	}
	if len(b.SeenHistory) != 3 {
		t.Fatalf("manga seen = %d", len(b.SeenHistory))
	}
	if b.SeenHistory[2].MangaChapterNumber == nil || *b.SeenHistory[2].MangaChapterNumber != 3 {
		t.Fatalf("chapter = %+v", b.SeenHistory[2])
	}
	if b.SeenHistory[0].EndedOn != nil {
		t.Fatalf("ended should be nil")
	}
	if len(b.Collections) != 1 || b.Collections[0].CollectionName != "Manga List" {
		t.Fatalf("manga collections = %+v", b.Collections)
	}
	if b.Reviews[0].Rating != nil || b.Reviews[0].Review != nil {
		t.Fatalf("empty review = %+v", b.Reviews)
	}

	r := out.Metadata[2]
	if r.Reviews[0].Rating == nil || *r.Reviews[0].Rating != 90 {
		t.Fatalf("review rating = %+v", r.Reviews)
	}
	if r.Reviews[0].Review.Visibility != "private" || *r.Reviews[0].Review.Text != "Summary\n\nReally good" {
		t.Fatalf("review data = %+v", r.Reviews[0].Review)
	}
	wantReviewDate, _ := time.Parse("2006-01-02 15:04:05", "2020-05-02 08:00:00")
	if !r.Reviews[0].Review.Date.Equal(wantReviewDate) {
		t.Fatalf("review date = %v", r.Reviews[0].Review.Date)
	}

	if out.Metadata[3].Lot != media.Anime || out.Metadata[3].Collections[0].CollectionName != "Favorite" {
		t.Fatalf("favourite anime = %+v", out.Metadata[3])
	}
	if out.Metadata[4].Lot != media.Manga || out.Metadata[4].Identifier != "30002" {
		t.Fatalf("favourite manga = %+v", out.Metadata[4])
	}
}
