//go:build live

package youtubemusic

import (
	"context"
	"testing"
	"time"

	"github.com/rurutheGeek/ikki/internal/media"
)

func TestLive(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	p := New()

	res, err := p.Search(ctx, media.Music, "Bohemian Rhapsody", 1)
	if err != nil {
		t.Fatalf("search: %v", err)
	}
	if len(res.Items) == 0 {
		t.Fatal("search: no results")
	}
	it := res.Items[0]
	t.Logf("search: total=%d has_next=%v (%d items) first=%q id=%s image=%q",
		res.Total, res.HasNext, len(res.Items), it.Title, it.Identifier, it.Image)

	d, err := p.Details(ctx, media.Music, it.Identifier)
	if err != nil {
		t.Fatalf("details %s: %v", it.Identifier, err)
	}
	t.Logf("details: %q year=%d runtime=%d by_various=%v album=%q people=%d groups=%d suggestions=%d images=%d url=%q",
		d.Title, d.PublishYear, d.Specifics.Runtime, d.Specifics.ByVariousArtists, d.Specifics.Album,
		len(d.People), len(d.Groups), len(d.Suggestions), len(d.Images), d.SourceURL)
	if len(d.People) > 0 {
		t.Logf("person: %q id=%s", d.People[0].Name, d.People[0].Identifier)
	}
	if len(d.Groups) > 0 {
		t.Logf("group: %q id=%s", d.Groups[0].Title, d.Groups[0].Identifier)
		g, err := p.GroupDetails(ctx, media.Music, d.Groups[0].Identifier)
		if err != nil {
			t.Fatalf("group details %s: %v", d.Groups[0].Identifier, err)
		}
		t.Logf("group details: %q desc=%d items=%d images=%d url=%q",
			g.Title, len(g.Description), len(g.Items), len(g.Images), g.SourceURL)
		if len(g.Items) > 0 {
			t.Logf("group first item: %q id=%s year=%d", g.Items[0].Title, g.Items[0].Identifier, g.Items[0].PublishYear)
		}
	}
	if len(d.People) > 0 {
		person, err := p.PersonDetails(ctx, d.People[0].Identifier)
		if err != nil {
			t.Fatalf("person details %s: %v", d.People[0].Identifier, err)
		}
		t.Logf("person details: %q desc=%d works=%d images=%d url=%q",
			person.Name, len(person.Description), len(person.Works), len(person.Images), person.SourceURL)
		if len(person.Works) > 0 {
			t.Logf("person first work: %q id=%s role=%q", person.Works[0].Item.Title, person.Works[0].Item.Identifier, person.Works[0].Role)
		}
	}
}
