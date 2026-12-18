//go:build live

package mangaupdates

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

	res, err := p.Search(ctx, media.Manga, "Berserk", 1)
	if err != nil {
		t.Fatalf("search: %v", err)
	}
	if len(res.Items) == 0 {
		t.Fatal("search: no results")
	}
	it := res.Items[0]
	t.Logf("search: total=%d has_next=%v first=%q id=%s year=%d image=%q",
		res.Total, res.HasNext, it.Title, it.Identifier, it.PublishYear, it.Image)

	d, err := p.Details(ctx, media.Manga, it.Identifier)
	if err != nil {
		t.Fatalf("details %s: %v", it.Identifier, err)
	}
	t.Logf("details: %q status=%q year=%d rating=%.2f genres=%d people=%d volumes=%d chapters=%.0f images=%d suggestions=%d url=%q",
		d.Title, d.ProductionStatus, d.PublishYear, d.ProviderRating, len(d.Genres), len(d.People),
		d.Specifics.Volumes, d.Specifics.Chapters, len(d.Images), len(d.Suggestions), d.SourceURL)

	if len(d.People) > 0 {
		pe := d.People[0]
		pd, err := p.PersonDetails(ctx, pe.Identifier)
		if err != nil {
			t.Fatalf("person details %s: %v", pe.Identifier, err)
		}
		t.Logf("person: %q birth=%q place=%q works=%d images=%d", pd.Name, pd.BirthDate, pd.Place, len(pd.Works), len(pd.Images))
	}
}
