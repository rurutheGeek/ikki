//go:build live

package metron

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/rurutheGeek/ikki/internal/media"
)

func TestLive(t *testing.T) {
	username := os.Getenv("IKKI_METRON_USERNAME")
	password := os.Getenv("IKKI_METRON_PASSWORD")
	if username == "" || password == "" {
		t.Skip("skipped: needs key (IKKI_METRON_USERNAME / IKKI_METRON_PASSWORD)")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	p := New(username, password)

	res, err := p.Search(ctx, media.ComicBook, "Batman", 1)
	if err != nil {
		t.Fatalf("search: %v", err)
	}
	if len(res.Items) == 0 {
		t.Fatal("search: no results")
	}
	it := res.Items[0]
	t.Logf("search: total=%d has_next=%v (%d items) first=%q id=%s year=%d image=%q",
		res.Total, res.HasNext, len(res.Items), it.Title, it.Identifier, it.PublishYear, it.Image)

	d, err := p.Details(ctx, media.ComicBook, it.Identifier)
	if err != nil {
		t.Fatalf("details %s: %v", it.Identifier, err)
	}
	t.Logf("details: %q date=%q pages=%d people=%d free_creators=%d groups=%d suggestions=%d images=%d url=%q",
		d.Title, d.PublishDate, d.Specifics.Pages, len(d.People), len(d.FreeCreators),
		len(d.Groups), len(d.Suggestions), len(d.Images), d.SourceURL)
	if len(d.Groups) > 0 {
		g, err := p.GroupDetails(ctx, media.ComicBook, d.Groups[0].Identifier)
		if err != nil {
			t.Fatalf("group details %s: %v", d.Groups[0].Identifier, err)
		}
		t.Logf("group: %q desc=%d items=%d url=%q", g.Title, len(g.Description), len(g.Items), g.SourceURL)
	}
	if len(d.People) > 0 {
		person, err := p.PersonDetails(ctx, d.People[0].Identifier)
		if err != nil {
			t.Fatalf("person details %s: %v", d.People[0].Identifier, err)
		}
		t.Logf("person: %q desc=%d birth=%q death=%q images=%d url=%q",
			person.Name, len(person.Description), person.BirthDate, person.DeathDate, len(person.Images), person.SourceURL)
	}
}
