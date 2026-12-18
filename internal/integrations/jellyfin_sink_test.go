package integrations

import (
	"testing"

	"github.com/rurutheGeek/ikki/internal/media"
)

func TestJellyfinOfficialMovieCompleted(t *testing.T) {
	body := []byte(`{
		"NotificationType": "PlaybackStop",
		"ItemType": "Movie",
		"Provider_tmdb": "789",
		"PlayedToCompletion": true
	}`)
	got, err := (JellyfinSink{}).Parse(nil, nil, body)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 {
		t.Fatalf("got %d items", len(got))
	}
	p := got[0]
	if p.Lot != media.Movie || p.Source != media.TMDB || p.Identifier != "789" || p.Progress != 100 || p.WatchedOn != "Jellyfin" {
		t.Fatalf("unexpected progress: %+v", p)
	}
}

func TestJellyfinOfficialEpisodeWithStrings(t *testing.T) {
	body := []byte(`{
		"NotificationType": "PlaybackProgress",
		"ItemType": "Episode",
		"Provider_TMDB": "999",
		"SeriesProvider_TMDB": "202",
		"SeasonNumber00": "01",
		"EpisodeNumber00": "02",
		"PlaybackPositionTicks": "500",
		"RunTimeTicks": "2000",
		"PlayedToCompletion": "False"
	}`)
	got, err := (JellyfinSink{}).Parse(nil, nil, body)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 {
		t.Fatalf("got %d items", len(got))
	}
	p := got[0]
	if p.Lot != media.Show || p.Source != media.TMDB || p.Identifier != "202" || p.Progress != 25 {
		t.Fatalf("unexpected progress: %+v", p)
	}
	if p.Season != 1 || p.Episode != 2 {
		t.Fatalf("unexpected episode: %+v", p)
	}
}

func TestJellyfinNestedPayloadAndUserFilter(t *testing.T) {
	body := []byte(`{
		"Event": "Progress",
		"User": {"Name": "alice"},
		"Item": {"Type": "Movie", "Name": "Movie title", "RunTimeTicks": 1000, "ProviderIds": {"Tmdb": "123"}},
		"Session": {"PlayState": {"PositionTicks": 250}}
	}`)
	got, err := (JellyfinSink{}).Parse(map[string]string{"jellyfin_sink_username": "bob"}, nil, body)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 0 {
		t.Fatalf("expected user filter to ignore, got %+v", got)
	}
	got, err = (JellyfinSink{}).Parse(map[string]string{"jellyfin_sink_username": "alice"}, nil, body)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].Identifier != "123" || got[0].Progress != 25 {
		t.Fatalf("unexpected progress: %+v", got)
	}
}

func TestJellyfinTVDBFallbackAndMissingIDs(t *testing.T) {
	got, err := (JellyfinSink{}).Parse(nil, nil, []byte(`{
		"NotificationType": "PlaybackStart",
		"ItemType": "Movie",
		"Provider_tvdb": "555",
		"PlaybackPositionTicks": 50,
		"RunTimeTicks": 100
	}`))
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].Source != media.TVDB || got[0].Identifier != "555" || got[0].Progress != 50 {
		t.Fatalf("unexpected progress: %+v", got)
	}
	got, err = (JellyfinSink{}).Parse(nil, nil, []byte(`{
		"NotificationType": "PlaybackProgress",
		"ItemType": "Movie",
		"Provider_imdb": "tt123",
		"PlaybackPositionTicks": 50,
		"RunTimeTicks": 100
	}`))
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 0 {
		t.Fatalf("expected no items without tmdb/tvdb, got %+v", got)
	}
}

// The episode's own ID is passed on for the show lookup, never used as the show's ID.
func TestJellyfinEpisodeDoesNotUseEpisodeIDAsShowID(t *testing.T) {
	body := []byte(`{
		"NotificationType": "PlaybackProgress",
		"ItemType": "Episode",
		"Provider_tmdb": "68923",
		"SeriesName": "Babylon 5",
		"SeasonNumber": 3,
		"EpisodeNumber": 11,
		"PlaybackPositionTicks": 500,
		"RunTimeTicks": 2000
	}`)
	got, err := (JellyfinSink{}).Parse(nil, nil, body)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].Identifier != "" || got[0].EpisodeIDs["tmdb"] != "68923" || got[0].Title != "Babylon 5" ||
		got[0].Season != 3 || got[0].Episode != 11 {
		t.Fatalf("got %+v", got)
	}
}

func TestJellyfinNestedEpisodeUsesSeriesIDs(t *testing.T) {
	body := []byte(`{
		"Event": "Stop",
		"Series": {"ProviderIds": {"Tmdb": "110492", "Tvdb": "series-tvdb"}},
		"PositionTicks": 1000,
		"Item": {
			"Type": "Episode", "SeriesName": "Peacemaker",
			"ParentIndexNumber": 1, "IndexNumber": 2,
			"RunTimeTicks": 1000,
			"ProviderIds": {"Tmdb": "2438351", "Tvdb": "episode-tvdb"}
		}
	}`)
	got, err := (JellyfinSink{}).Parse(nil, nil, body)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].Identifier != "110492" || got[0].Source != media.TMDB || got[0].Season != 1 || got[0].Episode != 2 {
		t.Fatalf("unexpected progress: %+v", got)
	}
}
