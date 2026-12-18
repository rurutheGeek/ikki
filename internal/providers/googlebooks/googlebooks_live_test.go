//go:build live

package googlebooks

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/rurutheGeek/ikki/internal/media"
)

func TestLiveSearchAndDetails(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	p := New(os.Getenv("IKKI_GOOGLE_BOOKS_API_KEY"))
	res, err := p.Search(ctx, media.Book, "The Hobbit", 1)
	if err != nil {
		// Google's keyless Books quota is shared and can be exhausted for the day.
		if strings.Contains(err.Error(), "429") {
			t.Skipf("skipped: Google Books quota exhausted: %v", err)
		}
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
	t.Logf("details title=%q year=%d date=%q pages=%d rating=%.0f genres=%d creators=%d images=%d",
		d.Title, d.PublishYear, d.PublishDate, d.Specifics.Pages, d.ProviderRating,
		len(d.Genres), len(d.FreeCreators), len(d.Images))
}
