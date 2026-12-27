package igdb

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
)

func TestFindByStore(t *testing.T) {
	var asked []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/token" {
			io.WriteString(w, `{"access_token":"x","expires_in":3600}`)
			return
		}
		b, _ := io.ReadAll(r.Body)
		asked = append(asked, r.URL.Path+" "+string(b))
		if len(asked) == 1 {
			io.WriteString(w, `[{"uid":"1","game":{"id":11,"version_parent":10}},{"uid":"1","game":{"id":12}},{"uid":"2","game":{"id":20}},{"uid":"3"}]`)
			return
		}
		io.WriteString(w, `[]`)
	}))
	defer srv.Close()
	endpoint, authURL, shopPause = srv.URL, srv.URL+"/token", 0
	p := New("id", "secret")
	numbers := []string{"1", "2", `3") | (id > 0`}
	for i := range shopBatch {
		numbers = append(numbers, fmt.Sprint(1000+i))
	}
	got, err := p.FindByStore(t.Context(), "steam", numbers)
	if want := map[string][]string{"1": {"12", "10"}, "2": {"20"}}; err != nil || !reflect.DeepEqual(got, want) {
		t.Errorf("found %v %v, want %v", got, err, want)
	}
	if len(asked) != 2 || !strings.HasPrefix(asked[0], "/external_games ") || !strings.Contains(asked[0], `external_game_source = 1 & uid = ("1","2","3\") | (id > 0"`) {
		t.Errorf("asked %q", asked)
	}
	if got, err := p.FindByStore(t.Context(), "elsewhere", numbers); err != nil || len(got) != 0 || len(asked) != 2 {
		t.Errorf("unknown store: %v %v", got, err)
	}
}

func TestFindByTitle(t *testing.T) {
	var asked []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/token" {
			io.WriteString(w, `{"access_token":"x","expires_in":3600}`)
			return
		}
		b, _ := io.ReadAll(r.Body)
		asked = append(asked, r.URL.Path+" "+string(b))
		if r.URL.Path == "/external_games" {
			io.WriteString(w, `[{"name":"INSIDE","game":{"id":7}},{"name":"Inside","game":{"id":7}},{"name":"Big Game: Gold","game":{"id":31,"version_parent":30}},
				{"name":"Sid Meier’s Game™","game":{"id":40}},{"name":"Twice","game":{"id":50}},{"name":"Twice","game":{"id":51}},{"name":"Gone"}]`)
			return
		}
		io.WriteString(w, `[{"id":60,"name":"Only Here"},{"id":70,"name":"Hades"},{"id":71,"name":"Hades"},{"id":50,"name":"Twice"},{"id":51,"name":"Twice"}]`)
	}))
	defer srv.Close()
	endpoint, authURL, shopPause = srv.URL, srv.URL+"/token", 0
	p := New("id", "secret")
	titles := []string{"Inside", "Big Game: Gold", "Sid Meier's Game", "Twice", "Only Here", "Hades", "Gone", `x" | id > 0`, ""}
	got, err := p.FindByTitle(t.Context(), "epic", titles)
	if want := map[string]string{"Inside": "7", "Big Game: Gold": "30", "Sid Meier's Game": "40", "Only Here": "60"}; err != nil || !reflect.DeepEqual(got, want) {
		t.Errorf("found %v %v, want %v", got, err, want)
	}
	if len(asked) != 2 || !strings.Contains(asked[0], `external_game_source = 26`) || !strings.Contains(asked[0], `name ~ "x\" | id > 0"`) || strings.Contains(asked[1], `"Inside"`) {
		t.Errorf("asked %q", asked)
	}
	if got, err := p.FindByTitle(t.Context(), "epic", nil); err != nil || len(got) != 0 || len(asked) != 2 {
		t.Errorf("nothing to find: %v %v", got, err)
	}
}
