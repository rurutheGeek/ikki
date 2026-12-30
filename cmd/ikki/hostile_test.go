package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"math/rand/v2"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/rurutheGeek/ikki/internal/config"
	"github.com/rurutheGeek/ikki/internal/media"
	"github.com/rurutheGeek/ikki/internal/plugins"
)

// syncBuffer collects the log of a server.
type syncBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (s *syncBuffer) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.Write(p)
}

func (s *syncBuffer) take() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	defer s.b.Reset()
	return s.b.String()
}

// Not called here: they reach for the network, or end the session.
var notHostile = []string{"POST /auth/logout", "POST /settings/translation", "PATCH /api/v1/translation", "POST /settings/sources",
	"PUT /api/v1/source-keys/{id}", "GET /auth/oidc", "GET /auth/oidc/callback", "POST /settings/users/{id}", "POST /settings/password",
	"POST /settings/security"}

func fieldsIn(code string) (out []string) {
	for _, m := range regexp.MustCompile("(?:FormValue|Get|Form)\\(?\\[?\"([a-z_0-9]+)\"|`json:\"([a-z_0-9]+)").FindAllStringSubmatch(code, -1) {
		out = append(out, m[1]+m[2])
	}
	return out
}

// NF-5: no address answers a request that makes no sense with a failure of the
// server (502 is one of a service that ikki asked). The addresses and the names of their fields are read from the code,
// so a new one is tried too. IKKI_HOSTILE is how many seconds to go on.
func TestHostileInput(t *testing.T) {
	var routes, fields []string
	handler, code := map[string]string{}, map[string]string{} // of a route; of a function
	files, _ := filepath.Glob("../../internal/web/*.go")
	for _, f := range files {
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		for _, m := range regexp.MustCompile(`"((?:GET|POST|PUT|PATCH|DELETE) /[^"]*)"`).FindAllSubmatch(b, -1) {
			if !slices.Contains(notHostile, string(m[1])) {
				routes = append(routes, string(m[1]))
			}
		}
		for _, m := range regexp.MustCompile(`"((?:GET|POST|PUT|PATCH|DELETE) /[^"]*)", .*s\.(\w+)\)`).FindAllSubmatch(b, -1) {
			handler[string(m[1])] = string(m[2])
		}
		for _, f := range strings.Split(string(b), "\nfunc ")[1:] {
			if m := regexp.MustCompile(`^(?:\([^)]*\) )?(\w+)`).FindStringSubmatch(f); m != nil {
				code[m[1]] = f
			}
		}
		fields = append(fields, fieldsIn(string(b))...)
	}
	slices.Sort(fields)
	fields = slices.Compact(fields)
	kindFields := []string{"field_area", "field_address", "field_site", "field_seats", "field_orders", "field_orders.item", "field_orders.price", "field_with"}
	if len(routes) < 120 || len(fields) < 80 {
		t.Fatalf("only %d routes and %d fields found", len(routes), len(fields))
	}

	// the fields a route reads: those of its handler and of what that calls
	reads := map[string][]string{}
	for _, route := range routes {
		seen := map[string]bool{}
		var follow func(name string, depth int)
		follow = func(name string, depth int) {
			if seen[name] || depth > 3 {
				return
			}
			seen[name] = true
			reads[route] = append(reads[route], fieldsIn(code[name])...)
			for _, m := range regexp.MustCompile(`\b(?:s\.)?(\w+)\(`).FindAllStringSubmatch(code[name], -1) {
				if code[m[1]] != "" {
					follow(m[1], depth+1)
				}
			}
		}
		follow(handler[route], 0)
	}

	log := &syncBuffer{}
	a := newApp(t, func(c *config.Config) { c.DataDir = t.TempDir() })
	a.srv.Log = slog.New(slog.NewTextHandler(log, &slog.HandlerOptions{Level: slog.LevelError}))
	a.ts.Config.ErrorLog = slog.NewLogLogger(a.srv.Log.Handler(), slog.LevelError) // panics
	alice, bob := a.client(), a.client()
	u := alice.signup("alice")
	bob.signup("bob")
	notes := zipOf(t, zipped{name: "plugin.json", body: notesJSON}, zipped{name: "main.js", body: "export default () => {}"})
	a.srv.Integrations.Log, a.srv.Notifier.Log = a.srv.Log, a.srv.Log
	for _, p := range a.srv.Plugins.All() {
		if p.Native {
			a.srv.Plugins.SetState(t.Context(), p.ID, plugins.State{On: true})
		}
	}
	a.srv.ApplyPlugins()

	ids := []string{u.ID, bob.me().ID}
	seed := func() {
		alice.upload(notes)
		alice.upload(zipOf(t, zipped{name: "plugin.json", body: placesJSON}))
		alice.post("/settings/plugins", "plugin", "places", "plugin", "statistics", "plugin", "calendar", "plugin", "genres")
		if r := alice.post("/media/place/create", "title", "Menya", "field_area", "Shibuya"); r.Code == http.StatusSeeOther {
			m := strings.TrimPrefix(r.Location, "/item/")
			alice.post(r.Location+"/seen", "field_orders", "rows", "field_orders.item", "Special", "field_orders.price", "900")
			alice.post("/review", "entity_lot", "metadata", "entity_id", m, "rating", "4", "visibility", "public")
			ids = append(ids, m)
		}
		for lot, id := range map[string]string{"anime": "1", "manga": "m1", "show": "s1", "movie": "f1", "podcast": "p1"} {
			m := alice.open(lot, id)
			alice.post("/item/"+m+"/seen", "state", "in_progress", "progress", "10")
			alice.post("/review", "entity_lot", "metadata", "entity_id", m, "rating", "4", "text", "good", "visibility", "public")
			ids = append(ids, m)
		}
		a.st.DB.Exec(`INSERT OR IGNORE INTO person(id, source, identifier, name) VALUES ('per_1', 'anilist', '99', 'Someone')`)
		a.st.DB.Exec(`INSERT OR IGNORE INTO metadata_group(id, lot, source, identifier, title) VALUES ('grp_1', 'anime', 'anilist', '77', 'A series')`)
		alice.post("/settings/sharing", "action", "create_link", "name", "l")
		alice.post("/collections", "name", "Mine")
		alice.post("/settings/integrations", "action", "create", "provider", "generic_json_sink")
		alice.post("/settings/notifications", "action", "add", "lot", "discord", "discord_url", "http://127.0.0.1:1")
		var review string
		a.st.DB.QueryRow(`SELECT id FROM review ORDER BY random() LIMIT 1`).Scan(&review)
		bob.post("/review/"+review+"/comment", "text", "yes")
		for _, table := range []string{"seen", "review", "collection", "genre", "integration", "notification_platform"} {
			rows, err := a.st.DB.Query(`SELECT id FROM ` + table + ` ORDER BY random() LIMIT 6`)
			if err != nil {
				t.Fatal(err)
			}
			for rows.Next() {
				var id string
				rows.Scan(&id)
				ids = append(ids, id)
			}
			rows.Close()
		}
	}
	seed()
	t.Cleanup(func() { media.SetKinds(nil) })
	ids = append(ids, "anime", "place", "places", "jellyfin", "calendar", "notes", "nope", "anilist", "metadata")

	number, _ := strconv.ParseUint(os.Getenv("IKKI_HOSTILE_SEED"), 10, 64)
	if number == 0 {
		number = uint64(time.Now().UnixNano())
	}
	t.Logf("IKKI_HOSTILE_SEED=%d", number)
	rnd := rand.New(rand.NewPCG(number, 1))
	one := func(l []string) string { return l[rnd.IntN(len(l))] }
	words := []string{"", " ", "0", "-1", "1", "100", "101", "9223372036854775808", "1e400", "NaN", "Inf", "-Inf", "0.0000001", "true", "on", "null",
		"2026-02-30", "0000-00-00", "9999-12-31", "2026-13", "2026-01-02", "12:30", "4時間", "in_progress", "completed", "dropped", "on_a_hold", "public", "private",
		"add", "delete", "create", "remove", "enable", "disable", "run", "test", "anime", "manga", "video_game", "movie", "show", "music", "ja", "en", "xx",
		"' OR 1=1 --", "%", "_", "\"", "\\", "\x00", "\xff\xfe", "\r\nX: y", "<script>alert(1)</script>", "{{.}}", "../../etc/passwd", "//evil.test", "https://evil.test",
		"javascript:alert(1)", "日本語🎮\u202e", strings.Repeat("あ", 3000), "[]", "{}", `{"a":`, "metadata", "person", "metadata_group", "generic_json", "goodreads", "imdb"}
	value := func() string {
		if rnd.IntN(3) == 0 {
			return one(ids)
		}
		return one(words)
	}
	// what is there now, by the kind of path it belongs to
	there := map[string][]string{}
	look := func() {
		for path, query := range map[string]string{"item": `SELECT id FROM metadata`, "seen": `SELECT id FROM seen`, "review": `SELECT id FROM review`,
			"comment": `SELECT id FROM review_comment`, "collections": `SELECT id FROM collection`, "genres": `SELECT id FROM genre`, "group": `SELECT id FROM metadata_group`,
			"person": `SELECT id FROM person`, "user": `SELECT id FROM user`, "hooks": `SELECT id FROM integration`, "platform": `SELECT id FROM notification_platform`,
			"share": `SELECT id FROM access_link`} {
			rows, err := a.st.DB.Query(query + ` ORDER BY random() LIMIT 20`)
			if err != nil {
				t.Fatal(err)
			}
			there[path] = nil
			for rows.Next() {
				var id string
				rows.Scan(&id)
				there[path] = append(there[path], id)
			}
			rows.Close()
		}
		for path, as := range map[string]string{"items": "item", "reviews": "review", "comments": "comment", "groups": "group", "people": "person", "users": "user"} {
			there[path] = there[as]
		}
		there["media"], there["search"] = []string{"anime", "manga", "show", "movie", "podcast"}, []string{"anime", "movie"}
		there["plugins"], there["p"] = []string{"jellyfin", "calendar", "notes"}, []string{"notes"}
	}
	good := map[string][]string{"lot": {"anime", "manga", "show", "movie", "podcast", "ntfy", "email", "discord", "metadata"}, "source": {"anilist", "tmdb", "itunes", "custom", "generic_json", "goodreads"},
		"identifier": {"1", "2", "m1", "s1", "f1", "p1"}, "entity_lot": {"metadata", "person", "metadata_group"}, "provider": {"generic_json_sink", "kavita", "radarr", "jellyfin_sink"},
		"state": {"in_progress", "completed", "dropped", "on_a_hold"}, "rating": {"1", "4.5", "50", "100", "0"}, "visibility": {"public", "private"}, "progress": {"10", "100", "99.9"},
		"title": {"A work"}, "name": {"Mine", "Other"}, "text": {"Good. ||spoiler||"}, "review_scale": {"out_of_five", "out_of_ten", "out_of_hundred", "three_point_smiley"},
		"status": {"in_progress", "completed", "owned", "watchlist"}, "color_scheme": {"dark"}, "language": {"ja", "en"}, "ids": {"x"}}
	for _, c := range code {
		for _, m := range regexp.MustCompile(`case "([a-z_]+)"`).FindAllStringSubmatch(c, -1) {
			for _, f := range []string{"action", "what", "do", "set"} {
				good[f] = append(good[f], m[1])
			}
		}
	}
	valueOf := func(field string) string {
		if rnd.IntN(4) == 0 {
			return value()
		}
		if l := good[field]; len(l) > 0 {
			return one(l)
		}
		kind := map[string]string{"entity_id": "item", "metadata_id": "item", "item": "item", "ids": "item", "user": "user", "collection": "collections", "collection_id": "collections", "review_id": "review", "seen": "seen", "seen_id": "seen"}[field]
		if field == "id" {
			kind = []string{"hooks", "platform", "review", "seen", "collections", "share", "item"}[rnd.IntN(7)]
		}
		if l := there[kind]; len(l) > 0 {
			return one(l)
		}
		return value()
	}
	var any func(depth int) interface{}
	any = func(depth int) interface{} {
		switch n := rnd.IntN(12); {
		case n == 0:
			return nil
		case n == 1:
			return rnd.IntN(2) == 0
		case n == 2:
			return []float64{0, -1, 1, 100, 1e300, -1e300, 0.5, 9007199254740993}[rnd.IntN(8)]
		case n == 3 && depth < 3:
			return []interface{}{any(depth + 1), any(depth + 1)}
		case n == 4 && depth < 3:
			m := map[string]interface{}{}
			for range rnd.IntN(5) {
				m[one(fields)] = any(depth + 1)
			}
			return m
		}
		return value()
	}

	seconds, _ := strconv.Atoi(os.Getenv("IKKI_HOSTILE"))
	end := time.Now().Add(time.Duration(max(seconds, 2)) * time.Second)
	for i := 0; i < 2*len(routes) || time.Now().Before(end); i++ {
		route := one(routes)
		if i < len(routes) {
			route = routes[i]
		}
		if i%400 == 0 {
			for _, c := range []*client{alice, bob} { // with everything on
				if u := c.me(); u != nil {
					u.Preferences.FeaturesOff, u.Preferences.Plugins = nil, []string{"notes"}
					a.st.SetPreferences(t.Context(), u.ID, u.Preferences)
				}
			}
			seed()
			ids = ids[max(0, len(ids)-100):]
		}
		if i%40 == 0 {
			look()
		}
		method, path, _ := strings.Cut(route, " ")
		path = strings.ReplaceAll(path, "{$}", "")
		path = regexp.MustCompile(`\{[a-z]+(\.\.\.)?\}`).ReplaceAllStringFunc(path, func(string) string {
			before := strings.Split(strings.TrimPrefix(path, "/api/v1"), "/")[1]
			if l := there[before]; len(l) > 0 && rnd.IntN(8) > 0 {
				return one(l)
			}
			if v := url.PathEscape(value()); v != "" && v != "." {
				return v
			}
			return "x"
		})
		names := reads[route]
		if len(names) == 0 {
			names = fields
		}
		if strings.Contains(route, "seen") || strings.Contains(route, "create") || strings.Contains(route, "edit") || strings.Contains(route, "quick") {
			names = append(slices.Clone(names), kindFields...)
		}
		form := url.Values{}
		for _, f := range names {
			if rnd.IntN(4) > 0 {
				form.Add(f, valueOf(f))
			}
		}
		var body io.Reader
		kind := ""
		if method == "GET" {
			path += "?" + form.Encode()
		} else if strings.HasPrefix(path, "/api/") || strings.HasPrefix(path, "/hooks/") {
			kind = "application/json"
			var x interface{} = map[string]interface{}{}
			for _, f := range names {
				switch rnd.IntN(5) {
				case 0:
				case 1:
					x.(map[string]interface{})[f] = any(0)
				default:
					v := valueOf(f)
					if n, err := strconv.ParseFloat(v, 64); err == nil && n < 1e300 && n > -1e300 && f != "identifier" {
						x.(map[string]interface{})[f] = n
					} else {
						x.(map[string]interface{})[f] = v
					}
				}
			}
			if rnd.IntN(10) == 0 {
				x = any(0)
			}
			b, _ := json.Marshal(x)
			if rnd.IntN(20) == 0 {
				b = b[:len(b)/2]
			}
			body = bytes.NewReader(b)
		} else {
			kind = "application/x-www-form-urlencoded"
			body = strings.NewReader(form.Encode())
		}
		what := fmt.Sprintf("%s %s", method, path)
		var sent []byte
		if body != nil {
			sent, _ = io.ReadAll(body)
			what += " " + string(sent)
		}
		req, err := http.NewRequest(method, a.ts.URL+path, bytes.NewReader(sent))
		if err != nil {
			continue
		}
		if kind != "" {
			req.Header.Set("Content-Type", kind)
		}
		c := alice
		if rnd.IntN(5) == 0 {
			c = bob
		}
		req.Header.Set("Origin", c.origin)
		res, err := c.hc.Do(req)
		if err != nil {
			t.Fatalf("%s: %v %s", what, err, log.take())
		}
		answer, _ := io.ReadAll(res.Body)
		res.Body.Close()
		if res.StatusCode >= 500 && res.StatusCode != 502 {
			t.Errorf("%d: %.600s\n%.300s\n%.600s", res.StatusCode, what, answer, log.take())
		}
		if said := log.take(); said != "" {
			t.Errorf("%.600s\nlogged %.3000s", what, said)
		}
		if strings.Contains(string(answer), "<script>alert(1)") {
			t.Errorf("%.600s: the page has the script", what)
		}
		if l := res.Header.Get("Location"); strings.HasPrefix(l, "//") || strings.HasPrefix(l, "http") {
			t.Errorf("%.600s: leads to %s", what, l)
		}
	}
}
