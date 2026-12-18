package integrations

import (
	"bytes"
	"mime/multipart"
	"net/http"
	"testing"

	"github.com/rurutheGeek/ikki/internal/media"
)

func plexRequest(t *testing.T, payload string) (*http.Request, []byte) {
	t.Helper()
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	if err := mw.WriteField("payload", payload); err != nil {
		t.Fatal(err)
	}
	if err := mw.Close(); err != nil {
		t.Fatal(err)
	}
	req, err := http.NewRequest(http.MethodPost, "/hooks/x", nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", mw.FormDataContentType())
	return req, buf.Bytes()
}

func TestPlexMultipartProgressAndFilter(t *testing.T) {
	payload := `{"event":"media.pause","user":true,"owner":false,"Account":{"title":"alice"},"Metadata":{"type":"movie","duration":1000,"viewOffset":250,"Guid":[{"id":"tmdb://550"}]}}`
	req, body := plexRequest(t, payload)
	got, err := (PlexSink{}).Parse(map[string]string{"plex_username": "bob"}, req, body)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 0 {
		t.Fatalf("expected filtered out, got %+v", got)
	}
	got, err = (PlexSink{}).Parse(map[string]string{"plex_username": "alice"}, req, body)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 {
		t.Fatalf("got %d items", len(got))
	}
	p := got[0]
	if p.Lot != media.Movie || p.Source != media.TMDB || p.Identifier != "550" || p.Progress != 25 || p.WatchedOn != "Plex" {
		t.Fatalf("unexpected progress: %+v", p)
	}
}

func TestPlexScrobbleIsCompleteAndEpisodeNumbers(t *testing.T) {
	payload := `{"event":"media.scrobble","user":true,"owner":false,"Account":{"title":"alice"},"Metadata":{"type":"episode","grandparentTitle":"Show","parentIndex":1,"index":2,"duration":1000,"Guid":[{"id":"tvdb://999"}]}}`
	req, body := plexRequest(t, payload)
	got, err := (PlexSink{}).Parse(nil, req, body)
	if err != nil {
		t.Fatal(err)
	}
	// Plex sends the episode's IDs: they go to the show lookup, not into Identifier
	if len(got) != 1 || got[0].Lot != media.Show || got[0].Identifier != "" || got[0].EpisodeIDs["tvdb"] != "999" ||
		got[0].Title != "Show" || got[0].Progress != 100 || got[0].Season != 1 || got[0].Episode != 2 {
		t.Fatalf("unexpected progress: %+v", got)
	}
}

func TestPlexMissingPayloadAndDuration(t *testing.T) {
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	if err := mw.WriteField("other", "value"); err != nil {
		t.Fatal(err)
	}
	if err := mw.Close(); err != nil {
		t.Fatal(err)
	}
	req, _ := http.NewRequest(http.MethodPost, "/hooks/x", nil)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	if _, err := (PlexSink{}).Parse(nil, req, buf.Bytes()); err == nil {
		t.Fatal("expected error for missing payload")
	}

	payload := `{"event":"media.scrobble","Account":{"title":"alice"},"Metadata":{"type":"movie","Guid":[{"id":"tmdb://550"}]}}`
	req, body := plexRequest(t, payload)
	if _, err := (PlexSink{}).Parse(nil, req, body); err == nil {
		t.Fatal("expected error for missing duration")
	}
}

func TestPlexNoProviderIDsReturnsNoItems(t *testing.T) {
	payload := `{"event":"media.play","Account":{"title":"alice"},"Metadata":{"type":"movie","duration":1000,"Guid":[{"id":"imdb://tt123"}]}}`
	req, body := plexRequest(t, payload)
	got, err := (PlexSink{}).Parse(nil, req, body)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 0 {
		t.Fatalf("expected no items, got %+v", got)
	}
}
