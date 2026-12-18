package tmdb

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestFindShow(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer tok" {
			w.WriteHeader(401)
			return
		}
		switch r.URL.Path {
		case "/find/81189":
			if r.URL.Query().Get("external_source") != "tvdb_id" {
				t.Errorf("source = %s", r.URL.RawQuery)
			}
			// shape of TMDb's /find answer for an episode
			json.NewEncoder(w).Encode(map[string]any{"movie_results": []any{}, "tv_results": []any{},
				"tv_episode_results": []any{map[string]any{"id": 62085, "name": "Pilot", "season_number": 1, "episode_number": 1, "show_id": 1396}}})
		case "/find/tt0000000":
			json.NewEncoder(w).Encode(map[string]any{"tv_episode_results": []any{}})
		case "/search/tv":
			switch r.URL.Query().Get("query") {
			case "Severance":
				json.NewEncoder(w).Encode(map[string]any{"results": []any{
					map[string]any{"id": 95396, "name": "Severance", "original_name": "Severance"},
					map[string]any{"id": 1, "name": "Severance Pay", "original_name": "x"}}})
			case "Shogun":
				json.NewEncoder(w).Encode(map[string]any{"results": []any{
					map[string]any{"id": 126308, "name": "Shogun"}, map[string]any{"id": 1, "name": "Shogun"}}})
			default:
				json.NewEncoder(w).Encode(map[string]any{"results": []any{}})
			}
		}
	}))
	defer srv.Close()
	old := apiBase
	apiBase = srv.URL
	defer func() { apiBase = old }()
	p := New("tok", "")
	ctx := context.Background()
	for _, tc := range []struct {
		ids   map[string]string
		title string
		want  string
	}{
		{map[string]string{"tvdb": "81189"}, "", "1396"},
		{map[string]string{"imdb": "tt0000000"}, "Severance", "95396"}, // not found by ID: by exact name
		{nil, "Shogun", ""},  // two shows of that name: unsure
		{nil, "Nothing", ""}, // none
		{map[string]string{"tmdb": "5"}, "", ""},
	} {
		got, err := p.FindShow(ctx, tc.ids, tc.title)
		if err != nil || got != tc.want {
			t.Errorf("%v %q = %q, %v; want %q", tc.ids, tc.title, got, err, tc.want)
		}
	}
}
