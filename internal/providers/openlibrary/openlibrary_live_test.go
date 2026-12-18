//go:build live

package openlibrary

import (
	"context"
	"testing"
	"time"

	"github.com/rurutheGeek/ikki/internal/media"
)

func TestLiveSearchAndDetails(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	p := New()
	res, err := p.Search(ctx, media.Book, "The Hobbit", 1)
	if err != nil {
		t.Fatalf("search: %v", err)
	}
	if len(res.Items) == 0 {
		t.Fatal("search returned no items")
	}
	t.Logf("search total=%d hasNext=%v first=%+v", res.Total, res.HasNext, res.Items[0])
	d, err := p.Details(ctx, media.Book, res.Items[0].Identifier)
	if err != nil {
		t.Fatalf("details: %v", err)
	}
	t.Logf("details title=%q year=%d date=%q pages=%d genres=%d people=%d images=%d",
		d.Title, d.PublishYear, d.PublishDate, d.Specifics.Pages, len(d.Genres), len(d.People), len(d.Images))
	if len(d.People) > 0 {
		person, err := p.PersonDetails(ctx, d.People[0].Identifier)
		if err != nil {
			t.Fatalf("person details: %v", err)
		}
		t.Logf("person name=%q identifier=%q images=%d", person.Name, person.Identifier, len(person.Images))
	}
}
