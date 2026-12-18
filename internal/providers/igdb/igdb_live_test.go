//go:build live

package igdb

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/rurutheGeek/ikki/internal/media"
)

func TestLive(t *testing.T) {
	clientID := os.Getenv("IKKI_IGDB_CLIENT_ID")
	clientSecret := os.Getenv("IKKI_IGDB_CLIENT_SECRET")
	if clientID == "" || clientSecret == "" {
		t.Skip("IKKI_IGDB_CLIENT_ID / IKKI_IGDB_CLIENT_SECRET not set")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	p := New(clientID, clientSecret)

	res, err := p.Search(ctx, media.VideoGame, "The Witcher 3", 1)
	if err != nil {
		t.Fatalf("search: %v", err)
	}
	if len(res.Items) == 0 {
		t.Fatal("search: no results")
	}
	it := res.Items[0]
	t.Logf("search: total=%d has_next=%v first=%q id=%s year=%d image=%q",
		res.Total, res.HasNext, it.Title, it.Identifier, it.PublishYear, it.Image)

	d, err := p.Details(ctx, media.VideoGame, it.Identifier)
	if err != nil {
		t.Fatalf("details %s: %v", it.Identifier, err)
	}
	ttb := d.Specifics.TimeToBeat
	t.Logf("details: %q year=%d date=%q rating=%.2f genres=%d people=%d groups=%d platforms=%d suggestions=%d images=%d url=%q",
		d.Title, d.PublishYear, d.PublishDate, d.ProviderRating, len(d.Genres), len(d.People),
		len(d.Groups), len(d.Specifics.Platforms), len(d.Suggestions), len(d.Images), d.SourceURL)
	if ttb != nil {
		t.Logf("time to beat: hastily=%dm normally=%dm completely=%dm", ttb.Hastily, ttb.Normally, ttb.Completely)
	}

	if len(d.Groups) > 0 {
		g := d.Groups[0]
		gd, err := p.GroupDetails(ctx, media.VideoGame, g.Identifier)
		if err != nil {
			t.Fatalf("group details %s: %v", g.Identifier, err)
		}
		t.Logf("group: %q items=%d url=%q", gd.Title, len(gd.Items), gd.SourceURL)
	}
	if len(d.People) > 0 {
		pe := d.People[0]
		pd, err := p.PersonDetails(ctx, pe.Identifier)
		if err != nil {
			t.Fatalf("person details %s: %v", pe.Identifier, err)
		}
		t.Logf("person: %q role=%q description=%d chars works=%d website=%q url=%q",
			pd.Name, pe.Role, len(pd.Description), len(pd.Works), pd.Website, pd.SourceURL)
	}
}
