package integrations

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/rurutheGeek/ikki/internal/media"
)

func kavitaServer(t *testing.T, reads *int) *httptest.Server {
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/Plugin/authenticate" {
			if r.URL.Query().Get("apiKey") != "key" || r.URL.Query().Get("pluginName") != "ikki" {
				w.WriteHeader(401)
				return
			}
			io.WriteString(w, `{"id":1,"username":"ruru","token":"jwt"}`)
			return
		}
		if r.Header.Get("Authorization") != "Bearer jwt" {
			w.WriteHeader(401)
			return
		}
		switch r.URL.Path {
		case "/api/Library/libraries":
			io.WriteString(w, `[{"id":1,"name":"Manga","type":0},{"id":2,"name":"Books","type":2}]`)
		case "/api/Series/all-v2":
			var f map[string]any
			json.NewDecoder(r.Body).Decode(&f)
			st := f["statements"].([]any)[0].(map[string]any)
			if st["field"].(float64) != 20 || st["comparison"].(float64) != 1 {
				t.Errorf("filter = %v", f)
			}
			if r.URL.Query().Get("PageNumber") != "1" {
				io.WriteString(w, `[]`)
				return
			}
			now := time.Now().UTC().Format("2006-01-02T15:04:05.9999999")
			io.WriteString(w, `[
			 {"id":10,"name":"Berserk","pages":2000,"pagesRead":500,"latestReadDate":"`+now+`","libraryId":1,"aniListId":30002,"malId":2},
			 {"id":11,"name":"Old Read","pages":100,"pagesRead":100,"latestReadDate":"2020-01-01T00:00:00","libraryId":1,"aniListId":1},
			 {"id":12,"name":"Linked","pages":100,"pagesRead":100,"latestReadDate":"`+now+`","libraryId":1},
			 {"id":13,"name":"Some Novel","pages":300,"pagesRead":30,"latestReadDate":"`+now+`","libraryId":2}]`)
		case "/api/Series/metadata":
			if r.URL.Query().Get("seriesId") == "12" {
				io.WriteString(w, `{"webLinks":"https://example.com,https://www.mangaupdates.com/series/pb8uwds/x"}`)
			} else {
				io.WriteString(w, `{"webLinks":""}`)
			}
		case "/api/Reader/continue-point":
			*reads++
			if r.URL.Query().Get("seriesId") == "10" {
				io.WriteString(w, `{"minNumber":95,"number":"95","isSpecial":false}`)
			} else {
				io.WriteString(w, `{"minNumber":-100000,"number":"-100000","isSpecial":false}`)
			}
		default:
			w.WriteHeader(404)
		}
	}))
}

func TestKavitaFetch(t *testing.T) {
	reads := 0
	srv := kavitaServer(t, &reads)
	defer srv.Close()
	settings := map[string]string{"base_url": srv.URL + "/", "api_key": "key", "_since": time.Now().Add(-24 * time.Hour).UTC().Format(time.RFC3339)}
	items, err := NewKavitaYank().Fetch(t.Context(), settings)
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 3 || reads != 3 {
		t.Fatalf("old reads must be skipped: %d items, %d continue-point calls: %+v", len(items), reads, items)
	}
	b := items[0]
	if b.Source != media.AniList || b.Identifier != "30002" || b.Lot != media.Manga || b.Progress != 25 || b.Chapter != 95 || !b.Overall {
		t.Fatalf("berserk = %+v", b)
	}
	if l := items[1]; l.Source != media.MangaUpdates || l.Identifier != "pb8uwds" || l.Progress != 100 || l.Chapter != 0 {
		t.Fatalf("linked = %+v", l)
	}
	if n := items[2]; !n.MatchTitle || n.Title != "Some Novel" || n.Identifier != "" {
		t.Fatalf("novel = %+v", n)
	}
	delete(settings, "_since")
	items, _ = NewKavitaYank().Fetch(t.Context(), settings)
	if len(items) != 4 {
		t.Fatalf("without _since every started series is listed: %d", len(items))
	}
}

func TestKavitaThroughService(t *testing.T) {
	reads := 0
	srv := kavitaServer(t, &reads)
	defer srv.Close()
	s, it, ctx := newService(t)
	s.Register(NewKavitaYank())
	it.Provider = "kavita"
	items, err := NewKavitaYank().Fetch(ctx, map[string]string{"base_url": srv.URL, "api_key": "key"})
	if err != nil {
		t.Fatal(err)
	}
	msg, err := s.Apply(ctx, it, items)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(msg, "3 updated; not found: Some Novel") {
		t.Fatalf("msg = %q", msg)
	}
	h := history(t, s, it, media.Manga, media.AniList, "30002")
	if len(h) != 1 || h[0].Progress != 25 || h[0].Extra.Chapter != 95 || h[0].ProviderWatchedOn != "Kavita" {
		t.Fatalf("berserk history = %+v", h)
	}
	if h := history(t, s, it, media.Manga, media.MangaUpdates, "pb8uwds"); len(h) != 1 || h[0].State != media.Completed {
		t.Fatalf("linked history = %+v", h)
	}
	// the same data again changes nothing
	s.Apply(ctx, it, items)
	if h := history(t, s, it, media.Manga, media.MangaUpdates, "pb8uwds"); len(h) != 1 {
		t.Fatalf("second run added entries: %d", len(h))
	}
}
