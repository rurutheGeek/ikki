//go:build live

package myanimelist

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/rurutheGeek/ikki/internal/media"
)

func TestLive(t *testing.T) {
	clientID := os.Getenv("IKKI_MAL_CLIENT_ID")
	if clientID == "" {
		t.Skip("IKKI_MAL_CLIENT_ID not set")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	p := New(clientID)

	for _, tc := range []struct {
		lot   media.Lot
		query string
	}{
		{media.Anime, "Frieren"},
		{media.Manga, "Berserk"},
	} {
		res, err := p.Search(ctx, tc.lot, tc.query, 1)
		if err != nil {
			t.Fatalf("search %s: %v", tc.lot, err)
		}
		if len(res.Items) == 0 {
			t.Fatalf("search %s: no results", tc.lot)
		}
		it := res.Items[0]
		t.Logf("%s search: total=%d has_next=%v first=%q id=%s year=%d",
			tc.lot, res.Total, res.HasNext, it.Title, it.Identifier, it.PublishYear)

		d, err := p.Details(ctx, tc.lot, it.Identifier)
		if err != nil {
			t.Fatalf("details %s/%s: %v", tc.lot, it.Identifier, err)
		}
		t.Logf("%s details: %q status=%q year=%d date=%q rating=%.2f nsfw=%v genres=%d episodes=%d volumes=%d chapters=%.0f images=%d suggestions=%d",
			tc.lot, d.Title, d.ProductionStatus, d.PublishYear, d.PublishDate, d.ProviderRating, d.IsNSFW,
			len(d.Genres), d.Specifics.Episodes, d.Specifics.Volumes, d.Specifics.Chapters, len(d.Images), len(d.Suggestions))
	}
}
