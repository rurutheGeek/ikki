//go:build live

package spotify

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/rurutheGeek/ikki/internal/media"
)

func TestLive(t *testing.T) {
	clientID := os.Getenv("IKKI_SPOTIFY_CLIENT_ID")
	clientSecret := os.Getenv("IKKI_SPOTIFY_CLIENT_SECRET")
	if clientID == "" || clientSecret == "" {
		t.Skip("skipped: needs key (IKKI_SPOTIFY_CLIENT_ID / IKKI_SPOTIFY_CLIENT_SECRET)")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	p := New(clientID, clientSecret)

	res, err := p.Search(ctx, media.Music, "Bohemian Rhapsody", 1)
	if err != nil {
		t.Fatalf("search: %v", err)
	}
	if len(res.Items) == 0 {
		t.Fatal("search: no results")
	}
	it := res.Items[0]
	t.Logf("search: total=%d has_next=%v (%d items) first=%q id=%s year=%d image=%q",
		res.Total, res.HasNext, len(res.Items), it.Title, it.Identifier, it.PublishYear, it.Image)

	d, err := p.Details(ctx, media.Music, it.Identifier)
	if err != nil {
		t.Fatalf("details %s: %v", it.Identifier, err)
	}
	t.Logf("details: %q date=%q rating=%.0f runtime=%d album=%q by_various=%v nsfw=%v people=%d groups=%d images=%d url=%q",
		d.Title, d.PublishDate, d.ProviderRating, d.Specifics.Runtime, d.Specifics.Album,
		d.Specifics.ByVariousArtists, d.IsNSFW, len(d.People), len(d.Groups), len(d.Images), d.SourceURL)
	if len(d.Groups) > 0 {
		g, err := p.GroupDetails(ctx, media.Music, d.Groups[0].Identifier)
		if err != nil {
			t.Fatalf("group details %s: %v", d.Groups[0].Identifier, err)
		}
		t.Logf("group: %q items=%d images=%d url=%q", g.Title, len(g.Items), len(g.Images), g.SourceURL)
	}
	if len(d.People) > 0 {
		person, err := p.PersonDetails(ctx, d.People[0].Identifier)
		if err != nil {
			t.Fatalf("person details %s: %v", d.People[0].Identifier, err)
		}
		t.Logf("person: %q desc=%q works=%d images=%d url=%q",
			person.Name, person.Description, len(person.Works), len(person.Images), person.SourceURL)
	}
}
