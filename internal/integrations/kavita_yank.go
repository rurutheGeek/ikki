package integrations

import (
	"context"
	"fmt"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/rurutheGeek/ikki/internal/media"
	"github.com/rurutheGeek/ikki/internal/providers/common"
)

// KavitaYank reads reading progress from a Kavita server (0.8 or later).
// Each run asks for every series the user has started and looks closer only
// at the ones read since the last successful run.
type KavitaYank struct{}

func NewKavitaYank() *KavitaYank { return &KavitaYank{} }

func (KavitaYank) Provider() string { return "kavita" }

func (KavitaYank) Fields() []Field {
	return []Field{
		{Name: "base_url", Label: "integration.field.base_url", Type: "url", Required: true},
		{Name: "api_key", Label: "integration.field.api_key", Type: "password", Required: true},
	}
}

type kavitaSeries struct {
	ID             int    `json:"id"`
	Name           string `json:"name"`
	LocalizedName  string `json:"localizedName"`
	OriginalName   string `json:"originalName"`
	Pages          int    `json:"pages"`
	PagesRead      int    `json:"pagesRead"`
	LatestReadDate string `json:"latestReadDate"`
	LibraryID      int    `json:"libraryId"`
	AniListID      int    `json:"aniListId"`
	MalID          int    `json:"malId"`
	HardcoverID    int    `json:"hardcoverId"`
	MetronID       int    `json:"metronId"`
}

type kavitaChapter struct {
	MinNumber float64 `json:"minNumber"`
	Number    string  `json:"number"`
	IsSpecial bool    `json:"isSpecial"`
}

type kavitaClient struct {
	base    string
	headers map[string]string
}

func (c *kavitaClient) do(ctx context.Context, method, path string, body, out any) error {
	return common.Do(ctx, method, c.base+path, c.headers, body, out)
}

// login trades the auth key for a JWT. Kavita 0.9 also takes the key in the
// x-api-key header, older versions only through this plugin login.
func kavitaLogin(ctx context.Context, settings map[string]string) (*kavitaClient, error) {
	base := strings.TrimRight(strings.TrimSpace(settings["base_url"]), "/")
	key := strings.TrimSpace(settings["api_key"])
	var user struct {
		Token string `json:"token"`
	}
	q := url.Values{"apiKey": {key}, "pluginName": {"ikki"}}
	if err := common.Do(ctx, "POST", base+"/api/Plugin/authenticate?"+q.Encode(), nil, nil, &user); err != nil {
		return nil, fmt.Errorf("kavita login: %w", err)
	}
	if user.Token == "" {
		return nil, fmt.Errorf("kavita login: no token")
	}
	return &kavitaClient{base: base, headers: map[string]string{"Authorization": "Bearer " + user.Token, "x-api-key": key}}, nil
}

// kavitaTime parses Kavita's dates (with or without a zone).
func kavitaTime(s string) time.Time {
	for _, f := range []string{time.RFC3339Nano, "2006-01-02T15:04:05.9999999", "2006-01-02T15:04:05"} {
		if t, err := time.Parse(f, s); err == nil {
			return t
		}
	}
	return time.Time{}
}

var linkPatterns = []struct {
	re     *regexp.Regexp
	source media.Source
	lot    media.Lot
}{
	{regexp.MustCompile(`anilist\.co/manga/(\d+)`), media.AniList, media.Manga},
	{regexp.MustCompile(`myanimelist\.net/manga/(\d+)`), media.MyAnimeList, media.Manga},
	{regexp.MustCompile(`mangaupdates\.com/series/([0-9a-z]+)`), media.MangaUpdates, media.Manga},
	{regexp.MustCompile(`hardcover\.app/books/([^/?#]+)`), media.Hardcover, media.Book},
	{regexp.MustCompile(`openlibrary\.org/works/(OL\d+W)`), media.OpenLibrary, media.Book},
	{regexp.MustCompile(`metron\.cloud/series/(\d+)`), media.Metron, media.ComicBook},
}

// identify picks the provider id for a series: the ids Kavita stores, then
// links from the series metadata, then (by title) a work already in ikki.
func (k KavitaYank) identify(ctx context.Context, c *kavitaClient, s kavitaSeries, libType int) (Progress, bool) {
	p := Progress{Title: s.Name}
	switch {
	case s.AniListID > 0:
		p.Lot, p.Source, p.Identifier = media.Manga, media.AniList, strconv.Itoa(s.AniListID)
	case s.MalID > 0:
		p.Lot, p.Source, p.Identifier = media.Manga, media.MyAnimeList, strconv.Itoa(s.MalID)
	case s.HardcoverID > 0:
		p.Lot, p.Source, p.Identifier = media.Book, media.Hardcover, strconv.Itoa(s.HardcoverID)
	case s.MetronID > 0:
		p.Lot, p.Source, p.Identifier = media.ComicBook, media.Metron, strconv.Itoa(s.MetronID)
	}
	if p.Identifier != "" {
		return p, true
	}
	var meta struct {
		WebLinks string `json:"webLinks"`
	}
	if err := c.do(ctx, "GET", "/api/Series/metadata?seriesId="+strconv.Itoa(s.ID), nil, &meta); err == nil {
		for _, l := range strings.Split(meta.WebLinks, ",") {
			for _, lp := range linkPatterns {
				if m := lp.re.FindStringSubmatch(l); m != nil {
					p.Lot, p.Source, p.Identifier = lp.lot, lp.source, m[1]
					return p, true
				}
			}
		}
	}
	if libType == 3 { // image library
		return p, false
	}
	p.MatchTitle = true
	return p, true
}

func (k KavitaYank) Fetch(ctx context.Context, settings map[string]string) ([]Progress, error) {
	c, err := kavitaLogin(ctx, settings)
	if err != nil {
		return nil, err
	}
	var libs []struct {
		ID   int `json:"id"`
		Type int `json:"type"`
	}
	if err := c.do(ctx, "GET", "/api/Library/libraries", nil, &libs); err != nil {
		return nil, err
	}
	libType := map[int]int{}
	for _, l := range libs {
		libType[l.ID] = l.Type
	}
	// every series with any progress
	filter := map[string]any{
		"statements":  []map[string]any{{"field": 20, "comparison": 1, "value": "0"}},
		"combination": 1,
		"sortOptions": map[string]any{"sortField": 1, "isAscending": true},
		"limitTo":     0,
	}
	var since time.Time
	if v := settings["_since"]; v != "" {
		since, _ = time.Parse(time.RFC3339, v)
		since = since.Add(-time.Hour) // clock skew and reads that were still open
	}
	var out []Progress
	for page := 1; page <= 50; page++ {
		var series []kavitaSeries
		if err := c.do(ctx, "POST", fmt.Sprintf("/api/Series/all-v2?PageNumber=%d&PageSize=200", page), filter, &series); err != nil {
			return nil, err
		}
		for _, s := range series {
			if s.PagesRead <= 0 || s.Pages <= 0 {
				continue
			}
			if !since.IsZero() && kavitaTime(s.LatestReadDate).Before(since) {
				continue
			}
			p, ok := k.identify(ctx, c, s, libType[s.LibraryID])
			if !ok {
				continue
			}
			p.Overall, p.WatchedOn = true, "Kavita"
			p.Progress = float64(s.PagesRead) * 100 / float64(s.Pages)
			var ch kavitaChapter
			if err := c.do(ctx, "GET", "/api/Reader/continue-point?seriesId="+strconv.Itoa(s.ID), nil, &ch); err == nil && !ch.IsSpecial && ch.MinNumber > 0 && ch.MinNumber < 100000 {
				p.Chapter = ch.MinNumber
			}
			out = append(out, p)
		}
		if len(series) < 200 {
			break
		}
	}
	return out, nil
}
