package main

// Integration tests: the real handler, wiring and SQLite, with a fake media
// source so no test talks to the internet. Test IDs refer to docs/test-design.ja.md.

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"testing"

	"github.com/rurutheGeek/ikki/internal/config"
	"github.com/rurutheGeek/ikki/internal/db"
	"github.com/rurutheGeek/ikki/internal/media"
	"github.com/rurutheGeek/ikki/internal/providers/common"
	"github.com/rurutheGeek/ikki/internal/store"
	"github.com/rurutheGeek/ikki/internal/web"
)

// fakeSource is a media source with fixed works and no network.
type fakeSource struct {
	src   media.Source
	lots  []media.Lot
	works map[string]media.Details
}

func (f fakeSource) Source() media.Source { return f.src }
func (f fakeSource) Lots() []media.Lot    { return f.lots }

// failingWorks makes Details fail for these identifiers, and a search for
// "fail" fail (PV-3).
var failingWorks sync.Map

func (f fakeSource) Search(ctx context.Context, lot media.Lot, q string, page int) (media.SearchResults, error) {
	if q == "fail" {
		return media.SearchResults{}, &common.StatusError{Code: 503, Msg: "unavailable"}
	}
	var out media.SearchResults
	for id, d := range f.works {
		if d.Lot == lot && strings.Contains(strings.ToLower(d.Title), strings.ToLower(q)) {
			out.Items = append(out.Items, media.SearchItem{Lot: lot, Source: f.src, Identifier: id, Title: d.Title})
		}
	}
	out.Total = len(out.Items)
	return out, nil
}
func (f fakeSource) Details(ctx context.Context, lot media.Lot, id string) (media.Details, error) {
	if _, bad := failingWorks.Load(id); bad {
		return media.Details{}, &common.StatusError{Code: 500, Msg: "boom"}
	}
	d, ok := f.works[id]
	if !ok {
		return media.Details{}, media.ErrNotFound
	}
	d.Lot, d.Source, d.Identifier = lot, f.src, id
	return d, nil
}

func eps(n int) []media.Episode {
	var out []media.Episode
	for i := 1; i <= n; i++ {
		out = append(out, media.Episode{Number: i, Runtime: 50})
	}
	return out
}

var fakeSources = []media.Provider{
	fakeSource{media.AniList, []media.Lot{media.Anime, media.Manga}, map[string]media.Details{
		"1":  {Lot: media.Anime, Title: "Frieren", Genres: []string{"Fantasy"}, Specifics: media.Specifics{Episodes: 28, Runtime: 28 * 24}},
		"2":  {Lot: media.Anime, Title: "Dungeon Meshi", Specifics: media.Specifics{Episodes: 24}},
		"3":  {Lot: media.Anime, Title: "Mushishi"},
		"m1": {Lot: media.Manga, Title: "Vinland Saga", Specifics: media.Specifics{Chapters: 200, Volumes: 27}},
		"m2": {Lot: media.Manga, Title: "Ongoing Manga"}, // totals unknown
	}},
	fakeSource{media.TMDB, []media.Lot{media.Show, media.Movie}, map[string]media.Details{
		"s1": {Lot: media.Show, Title: "Severance", Specifics: media.Specifics{Seasons: []media.Season{
			{Number: 0, Name: "Specials", Episodes: eps(2)}, {Number: 1, Episodes: eps(9)}, {Number: 2, Episodes: eps(10)}}}},
		"f1": {Lot: media.Movie, Title: "Perfect Days", Specifics: media.Specifics{Runtime: 124}},
	}},
	fakeSource{media.ITunes, []media.Lot{media.Podcast}, map[string]media.Details{
		"p1": {Lot: media.Podcast, Title: "Rebuild", Specifics: media.Specifics{TotalPodcastEpisodes: 400}},
	}},
}

type app struct {
	t   *testing.T
	srv *web.Server
	ts  *httptest.Server
	st  *store.Store
}

func newApp(t *testing.T, edit ...func(*config.Config)) *app {
	t.Helper()
	return openApp(t, filepath.Join(t.TempDir(), "ikki.db"), edit...)
}

// openApp starts the server on the database at path.
func openApp(t *testing.T, path string, edit ...func(*config.Config)) *app {
	t.Helper()
	ctx := context.Background()
	d, err := db.Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { d.Close() })
	cfg := config.Config{DefaultLang: "en", BaseURL: "http://ikki.test"}
	for _, e := range edit {
		e(&cfg)
	}
	st := &store.Store{DB: d}
	srv := &web.Server{Cfg: cfg, Store: st, Registry: media.NewRegistry(fakeSources...), Version: "test",
		Log: slog.New(slog.NewTextHandler(io.Discard, nil))}
	wireFeatures(ctx, srv)
	ts := httptest.NewServer(srv.Handler())
	t.Cleanup(ts.Close)
	return &app{t: t, srv: srv, ts: ts, st: st}
}

// client is one browser.
type client struct {
	a      *app
	hc     *http.Client
	origin string
}

func (a *app) client() *client {
	jar, _ := cookiejar.New(nil)
	return &client{a: a, origin: a.ts.URL, hc: &http.Client{Jar: jar, CheckRedirect: func(*http.Request, []*http.Request) error {
		return http.ErrUseLastResponse
	}}}
}

type resp struct {
	Code     int
	Body     string
	Location string
	Header   http.Header
}

func (c *client) do(req *http.Request) resp {
	c.a.t.Helper()
	res, err := c.hc.Do(req)
	if err != nil {
		c.a.t.Fatal(err)
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(res.Body)
	return resp{Code: res.StatusCode, Body: string(b), Location: res.Header.Get("Location"), Header: res.Header}
}

func (c *client) get(path string) resp {
	req, _ := http.NewRequest("GET", c.a.ts.URL+path, nil)
	return c.do(req)
}

// post sends a form as a browser on this site would (with Origin).
func (c *client) post(path string, kv ...string) resp {
	form := url.Values{}
	for i := 0; i+1 < len(kv); i += 2 {
		form.Add(kv[i], kv[i+1])
	}
	req, _ := http.NewRequest("POST", c.a.ts.URL+path, strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	if c.origin != "" {
		req.Header.Set("Origin", c.origin)
	}
	return c.do(req)
}

// signup creates the account through the form (or, when sign-up is closed,
// the store) and logs this client in.
func (c *client) signup(name string) *store.User {
	c.a.t.Helper()
	r := c.post("/auth/signup", "name", name, "password", "password-"+name, "password2", "password-"+name)
	if r.Code != http.StatusSeeOther {
		c.a.t.Fatalf("signup %s: %d %s", name, r.Code, r.Body)
	}
	return c.me()
}

func (c *client) login(name, password string) resp {
	return c.post("/auth/login", "name", name, "password", password)
}

func (c *client) me() *store.User {
	c.a.t.Helper()
	u, _ := url.Parse(c.a.ts.URL)
	for _, ck := range c.hc.Jar.Cookies(u) {
		if ck.Name == "ikki_session" {
			req, _ := http.NewRequest("GET", c.a.ts.URL+"/api/v1/me", nil)
			req.AddCookie(ck)
			res, err := http.DefaultClient.Do(req)
			if err != nil {
				c.a.t.Fatal(err)
			}
			b, _ := io.ReadAll(res.Body)
			res.Body.Close()
			m := regexp.MustCompile(`"id":"(usr_[a-z0-9]+)"`).FindStringSubmatch(string(b))
			if m == nil {
				return nil
			}
			usr, err := c.a.st.User(context.Background(), m[1])
			if err != nil {
				c.a.t.Fatal(err)
			}
			return usr
		}
	}
	return nil
}

// open stores a work of the fake sources and returns its metadata id.
func (c *client) open(lot, id string) string {
	c.a.t.Helper()
	src := map[string]string{"anime": "anilist", "manga": "anilist", "show": "tmdb", "movie": "tmdb", "podcast": "itunes"}[lot]
	r := c.get(fmt.Sprintf("/open?lot=%s&source=%s&identifier=%s", lot, src, id))
	if r.Code != http.StatusSeeOther || !strings.HasPrefix(r.Location, "/item/") {
		c.a.t.Fatalf("open: %d %s", r.Code, r.Location)
	}
	mid := strings.TrimPrefix(r.Location, "/item/")
	if p := c.get("/item/" + mid); p.Code != 200 {
		c.a.t.Fatalf("item page: %d", p.Code)
	}
	return mid
}

func mustContain(t *testing.T, body, want string) {
	t.Helper()
	if !strings.Contains(body, want) {
		t.Fatalf("expected %q in page", want)
	}
}

func mustNotContain(t *testing.T, body, bad string) {
	t.Helper()
	if strings.Contains(body, bad) {
		t.Fatalf("did not expect %q in page", bad)
	}
}

func regexpFind(s, pattern string) string { return regexp.MustCompile(pattern).FindString(s) }

type configT = config.Config
