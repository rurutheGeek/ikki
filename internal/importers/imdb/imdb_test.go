package imdb

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/rurutheGeek/ikki/internal/media"
)

const ratingsCSV = `Const,Your Rating,Date Rated,Title,Original Title,URL,Title Type,IMDb Rating,Runtime (mins),Year,Genres,Num Votes,Release Date,Directors
tt0111161,9,2023-08-15,The Shawshank Redemption,The Shawshank Redemption,https://www.imdb.com/title/tt0111161/,Movie,9.3,142,1994,"Drama",2790000,1994-10-14,"Frank Darabont"
tt0903747,10,2019-01-02,Breaking Bad,Breaking Bad,https://www.imdb.com/title/tt0903747/,TV Series,9.5,49,2008,"Crime, Drama, Thriller",2100000,2008-01-20,"Vince Gilligan"
tt0000001,11,2020-01-01,Bad Rating,Bad Rating,https://www.imdb.com/title/tt0000001/,Movie,5.0,90,2020,Drama,10,2020-01-01,"Someone"
tt0000002,,not-a-date,Bad Date,Bad Date,https://www.imdb.com/title/tt0000002/,Movie,5.0,90,2020,Drama,10,2020-01-01,"Someone"
tt0000003,8,2021-03-04,Some Game,Some Game,https://www.imdb.com/title/tt0000003/,Video Game,8.0,0,2021,Action,10,2021-01-01,"Someone"`

const watchlistCSV = `Position,Const,Created,Modified,Description,Title,Original Title,URL,Title Type,IMDb Rating,Runtime (mins),Year,Genres,Num Votes,Release Date,Directors,Your Rating,Date Rated
1,tt0133093,2024-01-05,2024-01-05,,"The Matrix","The Matrix",https://www.imdb.com/title/tt0133093/,Movie,8.7,136,1999,"Action, Sci-Fi",2000000,1999-03-31,"Lana Wachowski, Lilly Wachowski",,`

func TestConvert(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer test-token" {
			t.Errorf("authorization = %q", r.Header.Get("Authorization"))
		}
		if r.URL.Query().Get("external_source") != "imdb_id" {
			t.Errorf("external_source = %q", r.URL.Query().Get("external_source"))
		}
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/find/tt0111161":
			_, _ = w.Write([]byte(`{"movie_results":[{"id":278,"title":"The Shawshank Redemption"}],"tv_results":[]}`))
		case "/find/tt0903747":
			_, _ = w.Write([]byte(`{"movie_results":[],"tv_results":[{"id":1396,"name":"Breaking Bad"}]}`))
		case "/find/tt0000001", "/find/tt0000002":
			_, _ = w.Write([]byte(`{"movie_results":[{"id":999}],"tv_results":[]}`))
		case "/find/tt0133093":
			_, _ = w.Write([]byte(`{"movie_results":[{"id":603,"title":"The Matrix"}],"tv_results":[]}`))
		default:
			t.Errorf("unexpected request %s", r.URL.String())
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	oldBase := tmdbAPIBase
	tmdbAPIBase = srv.URL
	defer func() { tmdbAPIBase = oldBase }()

	imp := New()
	if imp.Name() != "imdb" {
		t.Fatalf("name = %q", imp.Name())
	}
	opts := map[string]string{"tmdb_access_token": "test-token"}
	out, err := imp.Convert(context.Background(), opts, strings.NewReader(ratingsCSV))
	if err != nil {
		t.Fatal(err)
	}
	if len(out.Metadata) != 2 {
		t.Fatalf("metadata = %d, want 2", len(out.Metadata))
	}
	m := out.Metadata[0]
	if m.Lot != media.Movie || m.Source != media.TMDB || m.Identifier != "278" || m.SourceID != "tt0111161" {
		t.Fatalf("movie item = %+v", m)
	}
	if len(m.Collections) != 0 || len(m.SeenHistory) != 1 || len(m.Reviews) != 1 {
		t.Fatalf("movie fields = %+v", m)
	}
	if m.Reviews[0].Rating == nil || *m.Reviews[0].Rating != 90 {
		t.Fatalf("movie rating = %+v", m.Reviews)
	}
	if m.SeenHistory[0].StartedOn != nil || m.SeenHistory[0].EndedOn == nil ||
		!m.SeenHistory[0].EndedOn.Equal(time.Date(2023, 8, 15, 0, 0, 0, 0, time.UTC)) {
		t.Fatalf("movie seen = %+v", m.SeenHistory[0])
	}
	if len(m.SeenHistory[0].ProvidersConsumedOn) != 1 || m.SeenHistory[0].ProvidersConsumedOn[0] != "imdb" {
		t.Fatalf("movie providers = %+v", m.SeenHistory[0].ProvidersConsumedOn)
	}

	m = out.Metadata[1]
	if m.Lot != media.Show || m.Identifier != "1396" || m.SourceID != "tt0903747" {
		t.Fatalf("show item = %+v", m)
	}
	if m.Reviews[0].Rating == nil || *m.Reviews[0].Rating != 100 {
		t.Fatalf("show rating = %+v", m.Reviews)
	}
	if m.SeenHistory[0].EndedOn == nil || !m.SeenHistory[0].EndedOn.Equal(time.Date(2019, 1, 2, 0, 0, 0, 0, time.UTC)) {
		t.Fatalf("show seen = %+v", m.SeenHistory[0])
	}

	out, err = imp.Convert(context.Background(), opts, strings.NewReader(watchlistCSV))
	if err != nil {
		t.Fatal(err)
	}
	if len(out.Metadata) != 1 {
		t.Fatalf("watchlist metadata = %d, want 1", len(out.Metadata))
	}
	m = out.Metadata[0]
	if m.Lot != media.Movie || m.Identifier != "603" || m.SourceID != "tt0133093" {
		t.Fatalf("watchlist item = %+v", m)
	}
	if len(m.Collections) != 1 || m.Collections[0].CollectionName != "Watchlist" {
		t.Fatalf("watchlist collections = %+v", m.Collections)
	}
	if len(m.SeenHistory) != 0 || len(m.Reviews) != 0 {
		t.Fatalf("watchlist seen/reviews = %+v %+v", m.SeenHistory, m.Reviews)
	}
}

func TestMissingTokenSkipsItems(t *testing.T) {
	requests := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests++
		http.Error(w, "should not be called", http.StatusInternalServerError)
	}))
	defer srv.Close()

	oldBase := tmdbAPIBase
	tmdbAPIBase = srv.URL
	defer func() { tmdbAPIBase = oldBase }()

	imp := New()
	out, err := imp.Convert(context.Background(), map[string]string{}, strings.NewReader(ratingsCSV))
	if err != nil {
		t.Fatal(err)
	}
	if len(out.Metadata) != 0 {
		t.Fatalf("metadata = %+v", out.Metadata)
	}
	if requests != 0 {
		t.Fatalf("requests = %d, want 0", requests)
	}
}
