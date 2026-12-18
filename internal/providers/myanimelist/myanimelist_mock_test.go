package myanimelist

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/rurutheGeek/ikki/internal/media"
)

func TestMockDetails(t *testing.T) {
	calls := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		if r.Header.Get("x-mal-client-id") != "cid" {
			w.WriteHeader(401)
			return
		}
		io.WriteString(w, `{"id":52991,"title":"Sousou no Frieren","main_picture":{"large":"https://cdn/a.jpg"},
			"alternative_titles":{"en":"Frieren","ja":"葬送のフリーレン"},"start_date":"2023-09-29","mean":9.3,
			"num_episodes":28,"average_episode_duration":1470,"status":"finished_airing","nsfw":"white",
			"studios":[{"id":11,"name":"Madhouse"}],"pictures":[{"large":"https://cdn/a.jpg"},{"large":"https://cdn/b.jpg"}],
			"genres":[{"name":"Adventure"}]}`)
	}))
	defer srv.Close()
	endpoint = srv.URL
	p := New("cid")
	res, err := p.Search(context.Background(), media.Anime, "fr", 1)
	if err != nil || len(res.Items) != 0 || calls != 0 {
		t.Fatalf("short queries must not call MAL: %v %d", err, calls)
	}
	d, err := p.Details(context.Background(), media.Anime, "52991")
	if err != nil {
		t.Fatal(err)
	}
	if d.OriginalTitle != "葬送のフリーレン" || d.ProviderRating != 93 || d.Specifics.Episodes != 28 || d.Specifics.Runtime != 686 {
		t.Fatalf("details = %+v", d)
	}
	if len(d.Images) != 2 || len(d.FreeCreators) != 1 || d.FreeCreators[0].Role != "Studio" || d.ProductionStatus != "Finished Airing" {
		t.Fatalf("details = %+v", d)
	}
}
