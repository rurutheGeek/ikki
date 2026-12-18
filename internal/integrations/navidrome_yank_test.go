package integrations

import (
	"context"
	"crypto/md5"
	"encoding/hex"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/rurutheGeek/ikki/internal/media"
)

func TestNavidromeFetch(t *testing.T) {
	recent := time.Now().Add(-time.Hour).UTC().Format(time.RFC3339)
	old := time.Now().Add(-90 * 24 * time.Hour).UTC().Format(time.RFC3339)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		sum := md5.Sum([]byte("secret" + q.Get("s")))
		if q.Get("u") != "ruru" || q.Get("t") != hex.EncodeToString(sum[:]) || q.Get("f") != "json" {
			io.WriteString(w, `{"subsonic-response":{"status":"failed","error":{"code":40,"message":"Wrong username or password"}}}`)
			return
		}
		switch r.URL.Path {
		case "/rest/getAlbumList2":
			if q.Get("type") != "recent" || q.Get("offset") != "0" {
				t.Errorf("query = %v", q)
			}
			fmt.Fprintf(w, `{"subsonic-response":{"status":"ok","albumList2":{"album":[
				{"id":"al1","name":"A Night at the Opera","played":%q},
				{"id":"al2","name":"Old","played":%q}]}}}`, recent, old)
		case "/rest/getAlbum":
			if q.Get("id") != "al1" {
				t.Errorf("only recent albums should be opened, got %s", q.Get("id"))
			}
			fmt.Fprintf(w, `{"subsonic-response":{"status":"ok","album":{"id":"al1","song":[
				{"id":"s1","title":"Bohemian Rhapsody","artist":"Queen","duration":355,"played":%q,"musicBrainzId":"b1a9c0e9-d987-4042-ae91-78d6a3267d69"},
				{"id":"s2","title":"Love of My Life","artist":"Queen","duration":219,"played":%q},
				{"id":"s3","title":"Untagged","artist":"Nobody","duration":100,"played":%q},
				{"id":"s4","title":"Never played","artist":"Queen"},
				{"id":"s5","title":"Played long ago","artist":"Queen","played":%q,"musicBrainzId":"x"}]}}}`, recent, recent, recent, old)
		}
	}))
	defer srv.Close()
	n := NewNavidromeYank()
	n.FindRecording = func(ctx context.Context, title, artist string, d int) (string, error) {
		if title == "Love of My Life" && artist == "Queen" && d == 219 {
			return "lomlrec", nil
		}
		return "", nil
	}
	items, err := n.Fetch(t.Context(), map[string]string{"base_url": srv.URL + "/", "username": "ruru", "password": "secret"})
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 3 {
		t.Fatalf("items = %+v", items)
	}
	if items[0].Identifier != "b1a9c0e9-d987-4042-ae91-78d6a3267d69" || items[0].Lot != media.Music || items[0].Source != media.MusicBrainz {
		t.Fatalf("tagged = %+v", items[0])
	}
	if items[1].Identifier != "lomlrec" || !items[2].Unmatched {
		t.Fatalf("lookup = %+v %+v", items[1], items[2])
	}
	_, err = n.Fetch(t.Context(), map[string]string{"base_url": srv.URL, "username": "ruru", "password": "wrong"})
	if err == nil || err.Error() != "navidrome: Wrong username or password (40)" {
		t.Fatalf("err = %v", err)
	}

	s, it, ctx := newService(t)
	msg, err := s.Apply(ctx, it, items)
	if err != nil || msg != "2 updated; not found: Untagged / Nobody" {
		t.Fatalf("apply = %q %v", msg, err)
	}
	s.Apply(ctx, it, items)
	if h := history(t, s, it, media.Music, media.MusicBrainz, "lomlrec"); len(h) != 1 || h[0].State != media.Completed {
		t.Fatalf("history = %+v", h)
	}
}
