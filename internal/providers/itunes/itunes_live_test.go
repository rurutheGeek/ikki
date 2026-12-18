//go:build live

package itunes

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/rurutheGeek/ikki/internal/media"
)

func TestLive(t *testing.T) {
	locale := os.Getenv("IKKI_ITUNES_LOCALE")
	if locale == "" {
		locale = "en_us"
	}
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	p := New(locale)

	res, err := p.Search(ctx, media.Podcast, "Huberman Lab", 1)
	if err != nil {
		t.Fatalf("search: %v", err)
	}
	if len(res.Items) == 0 {
		t.Fatal("search: no results")
	}
	it := res.Items[0]
	t.Logf("search: locale=%s total=%d has_next=%v (%d items) first=%q id=%s year=%d image=%q",
		locale, res.Total, res.HasNext, len(res.Items), it.Title, it.Identifier, it.PublishYear, it.Image)

	d, err := p.Details(ctx, media.Podcast, it.Identifier)
	if err != nil {
		t.Fatalf("details %s: %v", it.Identifier, err)
	}
	t.Logf("details: %q year=%d date=%q genres=%d creators=%d episodes=%d total_episodes=%d suggestions=%d images=%d url=%q",
		d.Title, d.PublishYear, d.PublishDate, len(d.Genres), len(d.FreeCreators),
		len(d.Specifics.PodcastEpisodes), d.Specifics.TotalPodcastEpisodes,
		len(d.Suggestions), len(d.Images), d.SourceURL)
	if len(d.Specifics.PodcastEpisodes) > 0 {
		e := d.Specifics.PodcastEpisodes[0]
		t.Logf("episode: number=%d id=%s title=%q date=%q runtime=%d overview=%d image=%q",
			e.Number, e.ID, e.Title, e.PublishDate, e.Runtime, len(e.Overview), e.Image)
	}
}
