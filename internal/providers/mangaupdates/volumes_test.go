package mangaupdates

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/rurutheGeek/ikki/internal/media"
)

func TestExtractStatus(t *testing.T) {
	for _, c := range []struct {
		in       string
		vol, chs int
		status   string
	}{
		{"18 Volumes (Ongoing)", 18, 0, "Ongoing"},
		{"14 Volumes | 85 Chapters (Ongoing)", 14, 85, "Ongoing"},
		{"99 Chapters (Ongoing)", 0, 99, "Ongoing"},
		{"1 Volume (Complete)<BR>2 Bunkoban Volumes (Complete)", 1, 0, "Complete"},
		{"\n3 Wide-ban Volumes (Hiatus)\n9 Volumes (Complete)", 3, 0, "Hiatus"},
		{"7 Volumes (see notes) (Discontinued)", 7, 0, "Discontinued"},
		{"Oneshot (Complete)", 0, 0, "Complete"},
		{"", 0, 0, ""},
		{"N/A", 0, 0, ""},
	} {
		if v, ch, st := extractStatus(c.in); v != c.vol || ch != c.chs || st != c.status {
			t.Errorf("%q = %d, %d, %q", c.in, v, ch, st)
		}
	}
}

// catalog answers as MangaUpdates does and counts the requests.
type catalog struct {
	works    []map[string]any
	requests int
	broken   bool
}

func (c *catalog) RoundTrip(r *http.Request) (*http.Response, error) {
	c.requests++
	answer := func(code int, v any) (*http.Response, error) {
		b, _ := json.Marshal(v)
		return &http.Response{StatusCode: code, Status: http.StatusText(code), Header: http.Header{}, Body: io.NopCloser(strings.NewReader(string(b))), Request: r}, nil
	}
	if c.broken {
		return answer(503, "down")
	}
	if strings.HasSuffix(r.URL.Path, "/search") {
		var hits []map[string]any
		for _, w := range c.works {
			hits = append(hits, map[string]any{"hit_title": w["hit"], "record": map[string]any{"series_id": w["series_id"], "title": w["title"], "type": w["type"], "year": w["year"]}})
		}
		return answer(200, map[string]any{"results": hits})
	}
	for _, w := range c.works {
		b, _ := json.Marshal(w["series_id"])
		if strings.HasSuffix(r.URL.Path, "/"+string(b)) {
			return answer(200, w)
		}
	}
	return answer(404, "none")
}

func work(id int, title, hit, typ, year, status string, authors ...string) map[string]any {
	var as []map[string]any
	for _, a := range authors {
		as = append(as, map[string]any{"name": a, "type": "Author"})
	}
	return map[string]any{"series_id": id, "title": title, "hit": hit, "type": typ, "year": year, "status": status, "authors": as}
}

func TestVolumes(t *testing.T) {
	people := func(names ...string) (out []media.PersonRef) {
		for _, n := range names {
			out = append(out, media.PersonRef{Name: n})
		}
		return out
	}
	paladin := []map[string]any{
		work(1, "Saihate no Paladin (Novel)", "最果てのパラディン （小説）", "Novel", "2015", "10 Volumes (Ongoing)", "YANAGINO Kanata"),
		work(2, "Saihate no Paladin", "最果てのパラディン", "Manga", "2017", "15 Volumes | 77 Chapters (Ongoing)", "YANAGINO Kanata", "OKUBASHI Mutsumi"),
	}
	for _, c := range []struct {
		name  string
		works []map[string]any
		d     media.Details
		id    string
		n     int
	}{
		{"the manga, not the novel", paladin, media.Details{TitleJa: "最果てのパラディン", People: people("Kanata Yanagino")}, "2", 15},
		{"the novel, not the manga", paladin, media.Details{TitleJa: "最果てのパラディン", People: people("Kanata Yanagino"), Novel: true}, "1", 10},
		{"width, marks and long vowels do not matter", []map[string]any{work(3, "Spy x Family", "SPY×FAMILY", "Manga", "2019", "18 Volumes (Ongoing)", "ENDO Tatsuya")},
			media.Details{Title: "ＳＰＹ×ＦＡＭＩＬＹ", People: people("Tatsuya Endou")}, "3", 18},
		{"a reading after the name", []map[string]any{work(4, "Chiikawa", "ちいかわ", "Manga", "2021", "9 Volumes (Ongoing)", "Nagano (ナガノ)")},
			media.Details{TitleJa: "ちいかわ", PublishYear: 2020, People: people("Nagano")}, "4", 9},
		{"creators without a page", []map[string]any{work(5, "Nana", "NANA", "Manga", "2000", "21 Volumes (Hiatus)", "YAZAWA Ai")},
			media.Details{Title: "Nana", FreeCreators: []media.FreeCreator{{Name: "Ai Yazawa"}}}, "5", 21},
		{"the same title by someone else", []map[string]any{work(6, "Seishun", "青春", "Manga", "1990", "2 Volumes (Complete)", "A B")},
			media.Details{TitleJa: "青春", PublishYear: 2025, People: people("C D")}, "", 0},
		{"the author under another name, the same year", []map[string]any{work(7, "Kuma", "くま", "Manga", "2020", "4 Volumes (Ongoing)", "Pen Name")},
			media.Details{TitleJa: "くま", PublishYear: 2020, People: people("Real Name")}, "7", 4},
		{"two of them", []map[string]any{work(8, "Kuma", "くま", "Manga", "2020", "4 Volumes (Ongoing)", "X Y"), work(9, "Kuma (Z)", "くま", "Manga", "2020", "1 Volume (Ongoing)", "Z")},
			media.Details{TitleJa: "くま", PublishYear: 2020, People: people("Real Name")}, "", 0},
		{"a title that only looks alike", []map[string]any{work(10, "Kuma Kuma", "くまくま", "Manga", "2020", "4 Volumes (Ongoing)", "X Y")},
			media.Details{TitleJa: "くま", PublishYear: 2020, People: people("X Y")}, "", 0},
		{"no title to search for", paladin, media.Details{Title: "!!"}, "", 0},
	} {
		t.Run(c.name, func(t *testing.T) {
			cat := &catalog{works: c.works}
			old := media.HTTP.Transport
			media.HTTP.Transport = cat
			defer func() { media.HTTP.Transport = old }()
			id, n, err := New().Volumes(context.Background(), c.d, "")
			if id != c.id || n != c.n || (err != nil) != (c.id == "") || err != nil && !errors.Is(err, media.ErrNotFound) {
				t.Fatalf("got %q, %d, %v", id, n, err)
			}
			if id == "" {
				return
			}
			// the next time the work itself is enough
			cat.requests = 0
			if id2, n2, err := New().Volumes(context.Background(), c.d, id); id2 != id || n2 != n || err != nil || cat.requests != 1 {
				t.Fatalf("again: %q, %d, %v with %d requests", id2, n2, err, cat.requests)
			}
			cat.broken = true
			if _, _, err := New().Volumes(context.Background(), c.d, ""); err == nil || errors.Is(err, media.ErrNotFound) {
				t.Fatalf("a source that is down: %v", err)
			}
		})
	}
}
