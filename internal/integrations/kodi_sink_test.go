package integrations

import (
	"testing"

	"github.com/rurutheGeek/ikki/internal/media"
)

func TestKodiMovie(t *testing.T) {
	body := []byte(`{"lot":"movie","progress":25,"identifier":"550"}`)
	got, err := (KodiSink{}).Parse(nil, nil, body)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 {
		t.Fatalf("got %d items", len(got))
	}
	p := got[0]
	if p.Lot != media.Movie || p.Source != media.TMDB || p.Identifier != "550" || p.Progress != 25 || p.WatchedOn != "Kodi" {
		t.Fatalf("unexpected progress: %+v", p)
	}
}

func TestKodiShowEpisode(t *testing.T) {
	body := []byte(`{"lot":"show","progress":50,"identifier":"1396","show_season_number":1,"show_episode_number":2}`)
	got, err := (KodiSink{}).Parse(nil, nil, body)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].Lot != media.Show || got[0].Source != media.TMDB || got[0].Season != 1 || got[0].Episode != 2 || got[0].Progress != 50 {
		t.Fatalf("unexpected progress: %+v", got)
	}
}

func TestKodiMissingIdentifier(t *testing.T) {
	got, err := (KodiSink{}).Parse(nil, nil, []byte(`{"lot":"movie","progress":10}`))
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 0 {
		t.Fatalf("expected no items, got %+v", got)
	}
}
