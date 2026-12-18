//go:build live

package tmdb

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/rurutheGeek/ikki/internal/media"
)

func TestLiveSearchAndDetails(t *testing.T) {
	token := os.Getenv("IKKI_TMDB_ACCESS_TOKEN")
	if token == "" {
		t.Skip("IKKI_TMDB_ACCESS_TOKEN is not set")
	}
	locale := os.Getenv("IKKI_TMDB_LOCALE")
	if locale == "" {
		locale = "en-US"
	}
	ctx, cancel := context.WithTimeout(context.Background(), 120*time.Second)
	defer cancel()
	p := New(token, locale)

	res, err := p.Search(ctx, media.Movie, "The Matrix", 1)
	if err != nil {
		t.Fatalf("movie search: %v", err)
	}
	if len(res.Items) == 0 {
		t.Fatal("movie search returned no items")
	}
	t.Logf("movie search total=%d hasNext=%v first=%+v", res.Total, res.HasNext, res.Items[0])
	d, err := p.Details(ctx, media.Movie, res.Items[0].Identifier)
	if err != nil {
		t.Fatalf("movie details: %v", err)
	}
	t.Logf("movie details title=%q year=%d date=%q status=%q rating=%.0f runtime=%d genres=%d people=%d groups=%d suggestions=%d images=%d url=%q",
		d.Title, d.PublishYear, d.PublishDate, d.ProductionStatus, d.ProviderRating,
		d.Specifics.Runtime, len(d.Genres), len(d.People), len(d.Groups), len(d.Suggestions), len(d.Images), d.SourceURL)
	if len(d.Groups) > 0 {
		gd, err := p.GroupDetails(ctx, media.Movie, d.Groups[0].Identifier)
		if err != nil {
			t.Fatalf("group details: %v", err)
		}
		t.Logf("group title=%q items=%d images=%d url=%q", gd.Title, len(gd.Items), len(gd.Images), gd.SourceURL)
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

	sres, err := p.Search(ctx, media.Show, "Breaking Bad", 1)
	if err != nil {
		t.Fatalf("show search: %v", err)
	}
	if len(sres.Items) == 0 {
		t.Fatal("show search returned no items")
	}
	t.Logf("show search total=%d hasNext=%v first=%+v", sres.Total, sres.HasNext, sres.Items[0])
	sd, err := p.Details(ctx, media.Show, sres.Items[0].Identifier)
	if err != nil {
		t.Fatalf("show details: %v", err)
	}
	episodes := 0
	for _, se := range sd.Specifics.Seasons {
		episodes += len(se.Episodes)
	}
	t.Logf("show details title=%q year=%d date=%q status=%q rating=%.0f seasons=%d episodes=%d runtime=%d genres=%d people=%d suggestions=%d images=%d url=%q",
		sd.Title, sd.PublishYear, sd.PublishDate, sd.ProductionStatus, sd.ProviderRating,
		len(sd.Specifics.Seasons), episodes, sd.Specifics.Runtime, len(sd.Genres), len(sd.People),
		len(sd.Suggestions), len(sd.Images), sd.SourceURL)
	if len(sd.Specifics.Seasons) > 0 && len(sd.Specifics.Seasons[0].Episodes) > 0 {
		ep := sd.Specifics.Seasons[0].Episodes[0]
		t.Logf("first episode number=%d name=%q date=%q runtime=%d image=%q", ep.Number, ep.Name, ep.PublishDate, ep.Runtime, ep.Image)
	}
}
