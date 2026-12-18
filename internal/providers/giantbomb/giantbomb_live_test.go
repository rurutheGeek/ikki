//go:build live

package giantbomb

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/rurutheGeek/ikki/internal/media"
)

func TestLive(t *testing.T) {
	apiKey := os.Getenv("IKKI_GIANT_BOMB_API_KEY")
	if apiKey == "" {
		t.Skip("IKKI_GIANT_BOMB_API_KEY not set")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	p := New(apiKey)

	res, err := p.Search(ctx, media.VideoGame, "Half-Life", 1)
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
	t.Logf("details: %q year=%d date=%q genres=%d people=%d groups=%d platforms=%d suggestions=%d images=%d url=%q",
		d.Title, d.PublishYear, d.PublishDate, len(d.Genres), len(d.People), len(d.Groups),
		len(d.Specifics.Platforms), len(d.Suggestions), len(d.Images), d.SourceURL)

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
		t.Logf("person: %q role=%q description=%d chars works=%d birth=%q url=%q",
			pd.Name, pe.Role, len(pd.Description), len(pd.Works), pd.BirthDate, pd.SourceURL)
	}
}
