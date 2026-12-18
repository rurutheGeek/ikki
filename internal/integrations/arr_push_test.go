package integrations

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/rurutheGeek/ikki/internal/media"
)

func TestArrPush(t *testing.T) {
	var got []map[string]any
	var paths []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Api-Key") != "k" {
			w.WriteHeader(401)
			return
		}
		var m map[string]any
		json.NewDecoder(r.Body).Decode(&m)
		got = append(got, m)
		paths = append(paths, r.URL.Path)
		w.WriteHeader(201)
	}))
	defer srv.Close()
	set := map[string]string{"base_url": srv.URL + "/", "api_key": "k", "profile_id": "4", "root_folder": "/tv", "tag_ids": "1, 2", "collections": "Watchlist"}
	ctx := context.Background()
	show := PushMetadata{Lot: media.Show, Source: media.TMDB, Identifier: "1399", Title: "Game of Thrones", ExternalIDs: map[string]string{"tvdb": "121361"}}
	movie := PushMetadata{Lot: media.Movie, Source: media.TMDB, Identifier: "129", Title: "Spirited Away"}

	if err := NewSonarrPush().Push(ctx, set, PushEvent{Kind: "collection_add", Collection: "watchlist", Metadata: show}); err != nil {
		t.Fatal(err)
	}
	if err := NewSonarrPush().Push(ctx, set, PushEvent{Kind: "collection_add", Collection: "Owned", Metadata: show}); err != nil || len(got) != 1 {
		t.Fatalf("other collections must be skipped: %v %d", err, len(got))
	}
	if err := NewSonarrPush().Push(ctx, set, PushEvent{Kind: "collection_add", Collection: "Watchlist", Metadata: movie}); err != nil || len(got) != 1 {
		t.Fatal("sonarr must skip movies")
	}
	if err := NewRadarrPush().Push(ctx, set, PushEvent{Kind: "collection_add", Collection: "Watchlist", Metadata: movie}); err != nil {
		t.Fatal(err)
	}
	if paths[0] != "/api/v3/series" || got[0]["tvdbId"].(float64) != 121361 || got[0]["qualityProfileId"].(float64) != 4 || len(got[0]["tags"].([]any)) != 2 {
		t.Fatalf("sonarr body = %v %v", paths[0], got[0])
	}
	if paths[1] != "/api/v3/movie" || got[1]["tmdbId"].(float64) != 129 || got[1]["rootFolderPath"] != "/tv" {
		t.Fatalf("radarr body = %v %v", paths[1], got[1])
	}
	noTvdb := show
	noTvdb.ExternalIDs = nil
	if err := NewSonarrPush().Push(ctx, set, PushEvent{Kind: "collection_add", Collection: "Watchlist", Metadata: noTvdb}); err == nil {
		t.Fatal("expected an error without a tvdb id")
	}
}
