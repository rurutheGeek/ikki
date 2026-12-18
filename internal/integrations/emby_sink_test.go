package integrations

import (
	"bytes"
	"mime/multipart"
	"net/http"
	"testing"

	"github.com/rurutheGeek/ikki/internal/media"
)

func TestEmbyMovieJSON(t *testing.T) {
	body := []byte(`{
		"Event": "PlaybackProgress",
		"Item": {
			"Type": "Movie",
			"Name": "Fight Club",
			"RunTimeTicks": 1000,
			"ProviderIds": {"Tmdb": "550"}
		},
		"PlaybackInfo": {"PositionTicks": 250}
	}`)
	got, err := (EmbySink{}).Parse(nil, nil, body)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 {
		t.Fatalf("got %d items", len(got))
	}
	p := got[0]
	if p.Lot != media.Movie || p.Source != media.TMDB || p.Identifier != "550" || p.Progress != 25 || p.WatchedOn != "Emby" {
		t.Fatalf("unexpected progress: %+v", p)
	}
}

func TestEmbyEpisodeTVDBFallback(t *testing.T) {
	body := []byte(`{
		"Event": "PlaybackProgress",
		"Item": {
			"Type": "Episode",
			"SeriesName": "Show",
			"Name": "Episode One",
			"ParentIndexNumber": 2,
			"IndexNumber": 3,
			"RunTimeTicks": 2000,
			"ProviderIds": {}
		},
		"Series": {"ProviderIds": {"Tvdb": "777"}},
		"PlaybackInfo": {"PositionTicks": 500}
	}`)
	got, err := (EmbySink{}).Parse(nil, nil, body)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].Lot != media.Show || got[0].Source != media.TVDB || got[0].Identifier != "777" || got[0].Progress != 25 || got[0].Season != 2 || got[0].Episode != 3 {
		t.Fatalf("unexpected progress: %+v", got)
	}
}

func TestEmbyMultipartFields(t *testing.T) {
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	fields := map[string]string{
		"Event":        "PlaybackProgress",
		"Item":         `{"Type":"Movie","Name":"Fight Club","RunTimeTicks":1000,"ProviderIds":{"Tmdb":"550"}}`,
		"PlaybackInfo": `{"PositionTicks":250}`,
	}
	for k, v := range fields {
		if err := mw.WriteField(k, v); err != nil {
			t.Fatal(err)
		}
	}
	if err := mw.Close(); err != nil {
		t.Fatal(err)
	}
	req, err := http.NewRequest(http.MethodPost, "/hooks/x", nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", mw.FormDataContentType())
	got, err := (EmbySink{}).Parse(nil, req, buf.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].Identifier != "550" || got[0].Progress != 25 {
		t.Fatalf("unexpected progress: %+v", got)
	}
}

func TestEmbyNoIDsReturnsNoItems(t *testing.T) {
	body := []byte(`{
		"Event": "PlaybackProgress",
		"Item": {"Type": "Movie", "RunTimeTicks": 1000, "ProviderIds": {}},
		"PlaybackInfo": {"PositionTicks": 250}
	}`)
	got, err := (EmbySink{}).Parse(nil, nil, body)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 0 {
		t.Fatalf("expected no items, got %+v", got)
	}
}
