//go:build live

package musicbrainz

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/rurutheGeek/ikki/internal/media"
)

func TestLive(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 120*time.Second)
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
	for _, candidate := range res.Items {
		if strings.EqualFold(candidate.Title, "Bohemian Rhapsody") && candidate.PublishYear == 1975 {
			it = candidate
			break
		}
	}
	t.Logf("search: total=%d has_next=%v (%d items) first=%q id=%s year=%d",
		res.Total, res.HasNext, len(res.Items), it.Title, it.Identifier, it.PublishYear)

	d, err := p.Details(ctx, media.Music, it.Identifier)
	if err != nil {
		t.Fatalf("details %s: %v", it.Identifier, err)
	}
	t.Logf("details: %q year=%d date=%q runtime=%d by_various=%v album=%q people=%d groups=%d images=%d isrc=%q url=%q",
		d.Title, d.PublishYear, d.PublishDate, d.Specifics.Runtime, d.Specifics.ByVariousArtists,
		d.Specifics.Album, len(d.People), len(d.Groups), len(d.Images), d.ExternalIDs["isrc"], d.SourceURL)

	if len(d.Groups) > 0 {
		g, err := p.GroupDetails(ctx, media.Music, d.Groups[0].Identifier)
		if err != nil {
			t.Fatalf("group details %s: %v", d.Groups[0].Identifier, err)
		}
		t.Logf("group: %q desc=%q items=%d images=%d url=%q",
			g.Title, g.Description, len(g.Items), len(g.Images), g.SourceURL)
		if len(g.Items) > 0 {
			t.Logf("group first item: %q id=%s year=%d", g.Items[0].Title, g.Items[0].Identifier, g.Items[0].PublishYear)
		}
	}
	if len(d.People) > 0 {
		person, err := p.PersonDetails(ctx, d.People[0].Identifier)
		if err != nil {
			t.Fatalf("person details %s: %v", d.People[0].Identifier, err)
		}
		t.Logf("person: %q desc=%q works=%d url=%q",
			person.Name, person.Description, len(person.Works), person.SourceURL)
	}
}
