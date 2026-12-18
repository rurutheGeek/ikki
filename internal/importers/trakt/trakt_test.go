package trakt

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/rurutheGeek/ikki/internal/media"
	"github.com/rurutheGeek/ikki/internal/transfer"
)

func writeJSON(w http.ResponseWriter, body string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte(body))
}

func TestConvert(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("trakt-api-version") != "2" {
			t.Errorf("trakt-api-version = %q", r.Header.Get("trakt-api-version"))
		}
		if r.Header.Get("trakt-api-key") != "test-client-id" {
			t.Errorf("trakt-api-key = %q", r.Header.Get("trakt-api-key"))
		}
		switch r.URL.Path {
		case "/users/alice/lists":
			writeJSON(w, `[{"name":"My Custom List","description":"Custom description","ids":{"trakt":42}}]`)
		case "/users/alice/lists/42/items":
			writeJSON(w, `[{"movie":{"title":"Movie Three","ids":{"trakt":3,"tmdb":103}}}]`)
		case "/users/alice/watchlist":
			writeJSON(w, `[{"movie":{"title":"Movie One","ids":{"trakt":1,"tmdb":101}}}]`)
		case "/users/alice/favorites":
			writeJSON(w, `[{"movie":{"title":"Movie Two","ids":{"trakt":2,"tmdb":102}}}]`)
		case "/users/alice/collection/movies":
			writeJSON(w, `[{"movie":{"title":"Owned Movie","ids":{"trakt":4,"tmdb":104}}}]`)
		case "/users/alice/collection/shows":
			writeJSON(w, `[]`)
		case "/users/alice/ratings/movies":
			writeJSON(w, `[{"movie":{"title":"Movie One","ids":{"trakt":1,"tmdb":101}},"rating":8,"rated_at":"2024-02-01T00:00:00.000Z"}]`)
		case "/users/alice/ratings/shows":
			writeJSON(w, `[{"show":{"title":"Show Two","ids":{"trakt":12,"tmdb":112}},"rating":2,"rated_at":"2024-02-02T12:30:00Z"}]`)
		case "/users/alice/ratings/seasons":
			writeJSON(w, `[{"show":{"ids":{"trakt":13,"tmdb":113}},"season":{"number":3,"ids":{"trakt":113,"tmdb":213}},"rating":3,"rated_at":"2024-02-03T00:00:00Z"}]`)
		case "/users/alice/ratings/episodes":
			writeJSON(w, `[{"show":{"ids":{"trakt":14,"tmdb":114}},"episode":{"season":4,"number":5,"ids":{"trakt":114,"tmdb":214}},"rating":4,"rated_at":"2024-02-04T00:00:00Z"}]`)
		case "/users/alice/history":
			if r.Method == http.MethodHead {
				w.Header().Set("X-Pagination-Page-Count", "2")
				w.WriteHeader(http.StatusOK)
				return
			}
			if r.URL.Query().Get("limit") != "1000" {
				t.Errorf("history limit = %q", r.URL.Query().Get("limit"))
			}
			switch r.URL.Query().Get("page") {
			case "1":
				writeJSON(w, `[
					{"movie":{"ids":{"trakt":5,"tmdb":105}},"watched_at":"2024-01-02T00:00:00Z"},
					{"show":{"ids":{"trakt":8,"tmdb":108}},"watched_at":"2024-01-04T00:00:00Z"}
				]`)
			case "2":
				writeJSON(w, `[
					{"movie":{"ids":{"trakt":6,"tmdb":106}},"watched_at":"2024-01-01T00:00:00Z"},
					{"episode":{"season":3,"number":4,"ids":{"trakt":117,"tmdb":217}},"show":{"ids":{"trakt":7,"tmdb":107}},"watched_at":"2024-01-03T00:00:00Z"}
				]`)
			default:
				http.NotFound(w, r)
			}
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	oldBase := apiBase
	apiBase = srv.URL
	defer func() { apiBase = oldBase }()

	imp := New()
	if imp.Name() != "trakt" {
		t.Fatalf("name = %q", imp.Name())
	}
	out, err := imp.Convert(context.Background(), map[string]string{"username": "alice", "trakt_client_id": "test-client-id"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(out.Metadata) != 11 {
		t.Fatalf("metadata = %d, want 11", len(out.Metadata))
	}

	byID := func(sourceID string) []transfer.MetadataItem {
		var res []transfer.MetadataItem
		for _, m := range out.Metadata {
			if m.SourceID == sourceID {
				res = append(res, m)
			}
		}
		return res
	}

	owned := byID("4")
	if len(owned) != 1 || owned[0].Lot != media.Movie || owned[0].Source != media.TMDB || owned[0].Identifier != "104" {
		t.Fatalf("owned movie = %+v", owned)
	}
	if len(owned[0].Collections) != 1 || owned[0].Collections[0].CollectionName != "Owned" {
		t.Fatalf("owned collections = %+v", owned[0].Collections)
	}

	watchlist := byID("1")
	if len(watchlist) != 2 {
		t.Fatalf("movie one items = %+v", watchlist)
	}
	var rated, listed *transfer.MetadataItem
	for i := range watchlist {
		if len(watchlist[i].Reviews) > 0 {
			rated = &watchlist[i]
		}
		if len(watchlist[i].Collections) > 0 {
			listed = &watchlist[i]
		}
	}
	if listed == nil || listed.Collections[0].CollectionName != "Watchlist" {
		t.Fatalf("watchlist item = %+v", listed)
	}
	if rated == nil || len(rated.Reviews) != 1 {
		t.Fatalf("rated movie = %+v", rated)
	}
	rv := rated.Reviews[0]
	if rv.Rating == nil || *rv.Rating != 80 {
		t.Fatalf("movie rating = %+v", rv)
	}
	if rv.Review == nil || rv.Review.Spoiler == nil || *rv.Review.Spoiler {
		t.Fatalf("movie review = %+v", rv.Review)
	}
	if rv.Review.Date == nil || !rv.Review.Date.Equal(time.Date(2024, 2, 1, 0, 0, 0, 0, time.UTC)) {
		t.Fatalf("movie review date = %v", rv.Review.Date)
	}
	if rv.ShowSeasonNumber != nil || rv.ShowEpisodeNumber != nil {
		t.Fatalf("movie coordinates = %v %v", rv.ShowSeasonNumber, rv.ShowEpisodeNumber)
	}

	if m := byID("12"); len(m) != 1 || len(m[0].Reviews) != 1 || m[0].Reviews[0].Rating == nil || *m[0].Reviews[0].Rating != 20 {
		t.Fatalf("show rating = %+v", m)
	}
	if m := byID("13"); len(m) != 1 || len(m[0].Reviews) != 1 || *m[0].Reviews[0].Rating != 30 ||
		m[0].Reviews[0].ShowSeasonNumber == nil || *m[0].Reviews[0].ShowSeasonNumber != 3 || m[0].Reviews[0].ShowEpisodeNumber != nil {
		t.Fatalf("season rating = %+v", m)
	}
	if m := byID("14"); len(m) != 1 || len(m[0].Reviews) != 1 || *m[0].Reviews[0].Rating != 40 ||
		m[0].Reviews[0].ShowSeasonNumber == nil || *m[0].Reviews[0].ShowSeasonNumber != 4 ||
		m[0].Reviews[0].ShowEpisodeNumber == nil || *m[0].Reviews[0].ShowEpisodeNumber != 5 {
		t.Fatalf("episode rating = %+v", m)
	}

	if m := byID("3"); len(m) != 1 || len(m[0].Collections) != 1 || m[0].Collections[0].CollectionName != "My Custom List" {
		t.Fatalf("custom list item = %+v", m)
	}
	if m := byID("2"); len(m) != 1 || len(m[0].Collections) != 1 || m[0].Collections[0].CollectionName != "Favorites" {
		t.Fatalf("favorites item = %+v", m)
	}

	var history []transfer.MetadataItem
	for _, m := range out.Metadata {
		if len(m.SeenHistory) > 0 {
			history = append(history, m)
		}
	}
	if len(history) != 3 {
		t.Fatalf("history = %+v", history)
	}
	wantOrder := []string{"6", "5", "7"}
	for i, want := range wantOrder {
		if history[i].SourceID != want {
			t.Fatalf("history[%d] = %s, want %s", i, history[i].SourceID, want)
		}
		s := history[i].SeenHistory[0]
		if len(s.ProvidersConsumedOn) != 1 || s.ProvidersConsumedOn[0] != "trakt" {
			t.Fatalf("history providers = %+v", s.ProvidersConsumedOn)
		}
		if s.EndedOn == nil {
			t.Fatalf("history ended = nil")
		}
	}
	if history[2].Lot != media.Show || history[2].Reviews != nil && len(history[2].Reviews) != 0 {
		t.Fatalf("history show = %+v", history[2])
	}
	s := history[2].SeenHistory[0]
	if s.ShowSeasonNumber == nil || *s.ShowSeasonNumber != 3 || s.ShowEpisodeNumber == nil || *s.ShowEpisodeNumber != 4 {
		t.Fatalf("history show coordinates = %+v", s)
	}
	if s.EndedOn == nil || !s.EndedOn.Equal(time.Date(2024, 1, 3, 0, 0, 0, 0, time.UTC)) {
		t.Fatalf("history show ended = %v", s.EndedOn)
	}

	if len(out.Collections) != 3 {
		t.Fatalf("collections = %+v", out.Collections)
	}
	if out.Collections[0].Name != "My Custom List" || out.Collections[0].Description == nil || *out.Collections[0].Description != "Custom description" {
		t.Fatalf("custom collection = %+v", out.Collections[0])
	}
	if out.Collections[1].Name != "Watchlist" || out.Collections[1].Description != nil {
		t.Fatalf("watchlist collection = %+v", out.Collections[1])
	}
	if out.Collections[2].Name != "Favorites" || out.Collections[2].Description != nil {
		t.Fatalf("favorites collection = %+v", out.Collections[2])
	}
}
