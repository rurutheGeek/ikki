package integrations

import (
	"testing"

	"github.com/rurutheGeek/ikki/internal/media"
)

func TestGenericJSONSinkSeenEntries(t *testing.T) {
	body := []byte(`{
		"metadata": [
			{
				"lot": "show",
				"source_id": "My Show",
				"identifier": "1234",
				"source": "tmdb",
				"seen_history": [
					{
						"state": "in_progress",
						"progress": 40,
						"show_season_number": 1,
						"show_episode_number": 3,
						"providers_consumed_on": ["Jellyfin"]
					},
					{
						"state": "completed",
						"progress": 100,
						"show_season_number": 1,
						"show_episode_number": 4
					}
				]
			},
			{
				"lot": "manga",
				"source_id": "Some Manga",
				"identifier": "42",
				"source": "anilist",
				"seen_history": [
					{
						"state": "in_progress",
						"progress": 10,
						"manga_volume_number": 2,
						"manga_chapter_number": 12.5
					}
				]
			}
		]
	}`)
	got, err := (GenericJSONSink{}).Parse(nil, nil, body)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 3 {
		t.Fatalf("got %d items: %+v", len(got), got)
	}
	first := got[0]
	if first.Lot != media.Show || first.Source != media.TMDB || first.Identifier != "1234" || first.Title != "My Show" || first.Progress != 40 || first.Season != 1 || first.Episode != 3 || first.WatchedOn != "Jellyfin" {
		t.Fatalf("unexpected first item: %+v", first)
	}
	if got[1].Progress != 100 || got[1].Episode != 4 {
		t.Fatalf("unexpected second item: %+v", got[1])
	}
	third := got[2]
	if third.Lot != media.Manga || third.Source != media.AniList || third.Identifier != "42" || third.Progress != 10 || third.Volume != 2 || third.Chapter != 12.5 {
		t.Fatalf("unexpected third item: %+v", third)
	}
}

func TestGenericJSONSinkInvalidJSON(t *testing.T) {
	if _, err := (GenericJSONSink{}).Parse(nil, nil, []byte(`{`)); err == nil {
		t.Fatal("expected error")
	}
}
