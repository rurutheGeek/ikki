//go:build live

package audible

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/rurutheGeek/ikki/internal/media"
)

func TestLive(t *testing.T) {
	locale := os.Getenv("IKKI_AUDIBLE_LOCALE")
	if locale == "" {
		locale = "us"
	}
	ctx, cancel := context.WithTimeout(context.Background(), 120*time.Second)
	defer cancel()
	p := New(locale)

	res, err := p.Search(ctx, media.AudioBook, "Harry Potter", 1)
	if err != nil {
		t.Fatalf("search: %v", err)
	}
	if len(res.Items) == 0 {
		t.Fatal("search: no results")
	}
	it := res.Items[0]
	t.Logf("search: locale=%s total=%d has_next=%v first=%q id=%s year=%d image=%q",
		locale, res.Total, res.HasNext, it.Title, it.Identifier, it.PublishYear, it.Image)

	d, err := p.Details(ctx, media.AudioBook, it.Identifier)
	if err != nil {
		t.Fatalf("details %s: %v", it.Identifier, err)
	}
	t.Logf("details: %q year=%d date=%q runtime=%d rating=%.1f genres=%d people=%d creators=%d groups=%d suggestions=%d images=%d url=%q",
		d.Title, d.PublishYear, d.PublishDate, d.Specifics.Runtime, d.ProviderRating,
		len(d.Genres), len(d.People), len(d.FreeCreators), len(d.Groups), len(d.Suggestions),
		len(d.Images), d.SourceURL)

	if len(d.Groups) > 0 {
		g := d.Groups[0]
		gd, err := p.GroupDetails(ctx, media.AudioBook, g.Identifier)
		if err != nil {
			t.Fatalf("group details %s: %v", g.Identifier, err)
		}
		t.Logf("group: %q items=%d images=%d url=%q", gd.Title, len(gd.Items), len(gd.Images), gd.SourceURL)
	}
	if len(d.People) > 0 {
		pe := d.People[0]
		pd, err := p.PersonDetails(ctx, pe.Identifier)
		if err != nil {
			t.Fatalf("person details %s: %v", pe.Identifier, err)
		}
		t.Logf("person: %q description=%d images=%d url=%q", pd.Name, len(pd.Description), len(pd.Images), pd.SourceURL)
	}
}
