//go:build live

package tvdb

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/rurutheGeek/ikki/internal/media"
)

func TestLiveSearchAndDetails(t *testing.T) {
	key := os.Getenv("IKKI_TVDB_API_KEY")
	if key == "" {
		t.Skip("IKKI_TVDB_API_KEY is not set")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 120*time.Second)
	defer cancel()
	p := New(key)

	res, err := p.Search(ctx, media.Show, "Breaking Bad", 1)
	if err != nil {
		t.Fatalf("show search: %v", err)
	}
	if len(res.Items) == 0 {
		t.Fatal("show search returned no items")
	}
	t.Logf("show search total=%d hasNext=%v first=%+v", res.Total, res.HasNext, res.Items[0])
	d, err := p.Details(ctx, media.Show, res.Items[0].Identifier)
	if err != nil {
		t.Fatalf("show details: %v", err)
	}
	episodes := 0
	for _, se := range d.Specifics.Seasons {
		episodes += len(se.Episodes)
	}
	t.Logf("show details title=%q year=%d date=%q status=%q seasons=%d episodes=%d runtime=%d genres=%d people=%d images=%d url=%q",
		d.Title, d.PublishYear, d.PublishDate, d.ProductionStatus, len(d.Specifics.Seasons),
		episodes, d.Specifics.Runtime, len(d.Genres), len(d.People), len(d.Images), d.SourceURL)
	if len(d.Specifics.Seasons) > 0 && len(d.Specifics.Seasons[0].Episodes) > 0 {
		ep := d.Specifics.Seasons[0].Episodes[0]
		t.Logf("first episode number=%d name=%q date=%q runtime=%d image=%q", ep.Number, ep.Name, ep.PublishDate, ep.Runtime, ep.Image)
	}
	for _, pe := range d.People {
		if strings.HasPrefix(pe.Identifier, "person:") {
			pd, err := p.PersonDetails(ctx, pe.Identifier)
			if err != nil {
				t.Fatalf("person details %s: %v", pe.Identifier, err)
			}
			t.Logf("person name=%q works=%d images=%d url=%q", pd.Name, len(pd.Works), len(pd.Images), pd.SourceURL)
			break
		}
	}

	mres, err := p.Search(ctx, media.Movie, "The Matrix", 1)
	if err != nil {
		t.Fatalf("movie search: %v", err)
	}
	if len(mres.Items) == 0 {
		t.Fatal("movie search returned no items")
	}
	t.Logf("movie search total=%d hasNext=%v first=%+v", mres.Total, mres.HasNext, mres.Items[0])
	md, err := p.Details(ctx, media.Movie, mres.Items[0].Identifier)
	if err != nil {
		t.Fatalf("movie details: %v", err)
	}
	t.Logf("movie details title=%q year=%d date=%q runtime=%d genres=%d people=%d groups=%d images=%d url=%q",
		md.Title, md.PublishYear, md.PublishDate, md.Specifics.Runtime, len(md.Genres),
		len(md.People), len(md.Groups), len(md.Images), md.SourceURL)
}
