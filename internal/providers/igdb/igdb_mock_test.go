package igdb

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestMockAPI(t *testing.T) {
	tokens := 0
	var bodies []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasPrefix(r.URL.Path, "/token"):
			tokens++
			if tokens == 1 {
				io.WriteString(w, `{"access_token":"old","expires_in":3600}`)
			} else {
				io.WriteString(w, `{"access_token":"new","expires_in":3600}`)
			}
			return
		case r.Header.Get("Authorization") == "Bearer old":
			w.WriteHeader(401)
			return
		}
		b, _ := io.ReadAll(r.Body)
		bodies = append(bodies, string(b))
		switch r.URL.Path {
		case "/games":
			io.WriteString(w, `[{"id":1942,"name":"The Witcher 3","first_release_date":1431993600,"cover":{"image_id":"co1wyy"},
				"involved_companies":[{"id":555,"developer":true,"company":{"id":908,"name":"CD Projekt RED"}}],
				"genres":[{"id":12,"name":"RPG"}],"release_dates":[{"platform":{"name":"PC"}},{"platform":{"name":"PC"}}]}]`)
		case "/game_time_to_beats":
			w.WriteHeader(500)
		case "/companies":
			io.WriteString(w, `[{"id":908,"name":"CD Projekt RED","developed":[{"id":1942,"name":"The Witcher 3"}]}]`)
		default:
			w.WriteHeader(404)
		}
	}))
	defer srv.Close()
	endpoint, authURL = srv.URL, srv.URL+"/token"
	p := New("id", "secret")
	ctx := context.Background()

	res, err := p.Search(ctx, "video_game", "ゼルダの伝説", 1)
	if err != nil {
		t.Fatal(err)
	}
	if tokens != 2 {
		t.Fatalf("expected a token refresh after 401, got %d token calls", tokens)
	}
	if len(res.Items) != 1 || res.Items[0].Identifier != "1942" || res.Items[0].PublishYear != 2015 {
		t.Fatalf("search = %+v", res.Items)
	}
	if !strings.Contains(bodies[0], `alternative_names.name ~ *"ゼルダの伝説"*`) {
		t.Fatalf("japanese query should search alternative names: %s", bodies[0])
	}
	res, _ = p.Search(ctx, "video_game", `witcher "3"`, 1)
	if !strings.Contains(bodies[1], `search "witcher \"3\""`) {
		t.Fatalf("ascii query should use full-text search: %s", bodies[1])
	}

	d, err := p.Details(ctx, "video_game", "1942")
	if err != nil {
		t.Fatalf("details should not fail when time to beat fails: %v", err)
	}
	if len(d.People) != 1 || d.People[0].Identifier != "company:908" || d.People[0].Role != "Development" {
		t.Fatalf("people = %+v", d.People)
	}
	if len(d.Specifics.Platforms) != 1 || d.Genres[0] != "RPG" {
		t.Fatalf("details = %+v", d)
	}
	pd, err := p.PersonDetails(ctx, "company:908")
	if err != nil || pd.Name != "CD Projekt RED" || len(pd.Works) != 1 {
		t.Fatalf("person = %+v %v", pd, err)
	}
}
