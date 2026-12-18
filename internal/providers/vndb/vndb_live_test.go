//go:build live

package vndb

import (
	"context"
	"testing"
	"time"

	"github.com/rurutheGeek/ikki/internal/media"
)

func TestLive(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	p := New()

	res, err := p.Search(ctx, media.VisualNovel, "Steins;Gate", 1)
	if err != nil {
		t.Fatalf("search: %v", err)
	}
	if len(res.Items) == 0 {
		t.Fatal("search: no results")
	}
	it := res.Items[0]
	t.Logf("search: total=%d has_next=%v first=%q id=%s year=%d image=%q",
		res.Total, res.HasNext, it.Title, it.Identifier, it.PublishYear, it.Image)

	d, err := p.Details(ctx, media.VisualNovel, it.Identifier)
	if err != nil {
		t.Fatalf("details %s: %v", it.Identifier, err)
	}
	t.Logf("details: %q status=%q year=%d date=%q rating=%.2f genres=%d people=%d length=%d images=%d url=%q",
		d.Title, d.ProductionStatus, d.PublishYear, d.PublishDate, d.ProviderRating,
		len(d.Genres), len(d.People), d.Specifics.Length, len(d.Images), d.SourceURL)

	if len(d.People) > 0 {
		pe := d.People[0]
		pd, err := p.PersonDetails(ctx, pe.Identifier)
		if err != nil {
			t.Fatalf("person details %s: %v", pe.Identifier, err)
		}
		t.Logf("person: %q description=%d chars url=%q", pd.Name, len(pd.Description), pd.SourceURL)
	}
}
