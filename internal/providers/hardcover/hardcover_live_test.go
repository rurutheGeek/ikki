//go:build live

package hardcover

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/rurutheGeek/ikki/internal/media"
)

func TestLiveSearchAndDetails(t *testing.T) {
	key := os.Getenv("IKKI_HARDCOVER_API_KEY")
	if key == "" {
		t.Skip("IKKI_HARDCOVER_API_KEY is not set")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	p := New(key)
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
	t.Logf("details title=%q year=%d date=%q pages=%d rating=%.0f genres=%d people=%d groups=%d images=%d",
		d.Title, d.PublishYear, d.PublishDate, d.Specifics.Pages, d.ProviderRating,
		len(d.Genres), len(d.People), len(d.Groups), len(d.Images))
}
