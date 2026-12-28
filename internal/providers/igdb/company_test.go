package igdb

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/rurutheGeek/ikki/internal/media"
)

type fixed struct{}

func (fixed) RoundTrip(r *http.Request) (*http.Response, error) {
	body := `[{"id":1,"name":"Atlus","developed":[
		{"id":10,"name":"Persona 4 Revival","first_release_date":1802908800,"game_type":8},
		{"id":11,"name":"Persona 4 Revival: Limited Box","first_release_date":1802908800,"game_type":0,"version_parent":10},
		{"id":12,"name":"Extra Dungeon","first_release_date":1802908800,"game_type":1},
		{"id":13,"name":"Persona 6"},
		{"id":14,"name":"Some Time","first_release_date":4102358400}],"published":[]}]`
	if strings.Contains(r.URL.Path, "token") {
		body = `{"access_token":"t","expires_in":3600}`
	}
	return &http.Response{StatusCode: 200, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(body)), Request: r}, nil
}

// Editions and extras of a game are no news; a game without a day has none.
func TestWorksOfACompany(t *testing.T) {
	old := media.HTTP.Transport
	media.HTTP.Transport = fixed{}
	defer func() { media.HTTP.Transport = old }()
	d, err := New("a", "b").PersonDetails(context.Background(), "company:1")
	if err != nil || len(d.Works) != 5 {
		t.Fatal(err, d.Works)
	}
	for i, want := range []media.PersonWork{{Release: "2027-02-18"}, {Release: "2027-02-18", Minor: true}, {Release: "2027-02-18", Minor: true}, {}, {Release: "2099"}} {
		if w := d.Works[i]; w.Release != want.Release || w.Minor != want.Minor {
			t.Errorf("%s: %q %v", w.Item.Title, w.Release, w.Minor)
		}
	}
}
