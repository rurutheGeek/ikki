// Package itunes provides podcasts from the iTunes Search API (no key needed).
package itunes

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/rurutheGeek/ikki/internal/media"
	"github.com/rurutheGeek/ikki/internal/providers/common"
)

const (
	apiURL   = "https://itunes.apple.com"
	pageSize = 20
)

// Provider talks to the iTunes search and lookup endpoints.
type Provider struct {
	locale string
}

// New returns an iTunes provider for a locale such as en_us or ja_jp.
func New(locale string) *Provider {
	locale = strings.ToLower(strings.TrimSpace(locale))
	if locale == "" {
		locale = "en_us"
	}
	return &Provider{locale: locale}
}

func (p *Provider) Source() media.Source { return media.ITunes }
func (p *Provider) Lots() []media.Lot    { return []media.Lot{media.Podcast} }

// genre accepts either a plain string or an object with a name.
type genre string

func (g *genre) UnmarshalJSON(b []byte) error {
	s := strings.TrimSpace(string(b))
	if s == "" || s == "null" {
		*g = ""
		return nil
	}
	if s[0] == '"' {
		var v string
		if err := json.Unmarshal(b, &v); err != nil {
			return err
		}
		*g = genre(v)
		return nil
	}
	var obj struct {
		Name string `json:"name"`
	}
	if err := json.Unmarshal(b, &obj); err != nil {
		return err
	}
	*g = genre(obj.Name)
	return nil
}

type item struct {
	WrapperType     string  `json:"wrapperType"`
	Kind            string  `json:"kind"`
	CollectionID    int64   `json:"collectionId"`
	TrackID         int64   `json:"trackId"`
	CollectionName  string  `json:"collectionName"`
	Genres          []genre `json:"genres"`
	TrackCount      int     `json:"trackCount"`
	TrackName       string  `json:"trackName"`
	Description     string  `json:"description"`
	ArtistName      string  `json:"artistName"`
	TrackTimeMillis *int64  `json:"trackTimeMillis"`
	ArtworkURL30    string  `json:"artworkUrl30"`
	ArtworkURL60    string  `json:"artworkUrl60"`
	ArtworkURL100   string  `json:"artworkUrl100"`
	ArtworkURL600   string  `json:"artworkUrl600"`
	ReleaseDate     string  `json:"releaseDate"`
}

func artwork(it item) []string {
	var out []string
	seen := map[string]bool{}
	for _, u := range []string{it.ArtworkURL600, it.ArtworkURL100, it.ArtworkURL60, it.ArtworkURL30} {
		if u != "" && !seen[u] {
			seen[u] = true
			out = append(out, u)
		}
	}
	return out
}

func searchItem(it item) media.SearchItem {
	images := artwork(it)
	img := ""
	if len(images) > 0 {
		img = images[0]
	}
	return media.SearchItem{
		Lot:         media.Podcast,
		Source:      media.ITunes,
		Identifier:  strconv.FormatInt(it.CollectionID, 10),
		Title:       it.CollectionName,
		Image:       img,
		PublishYear: common.Year(parseDate(it.ReleaseDate)),
	}
}

func (p *Provider) Search(ctx context.Context, lot media.Lot, query string, page int) (media.SearchResults, error) {
	var out media.SearchResults
	if page < 1 {
		page = 1
	}
	params := url.Values{
		"term":   {query},
		"media":  {"podcast"},
		"entity": {"podcast"},
		"lang":   {p.locale},
	}
	var resp struct {
		Results []item `json:"results"`
	}
	if err := common.GetJSON(ctx, apiURL+"/search?"+params.Encode(), nil, &resp); err != nil {
		return out, err
	}
	all := make([]media.SearchItem, 0, len(resp.Results))
	for _, r := range resp.Results {
		all = append(all, searchItem(r))
	}
	total := len(all)
	start := (page - 1) * pageSize
	end := page * pageSize
	if start > total {
		start = total
	}
	if end > total {
		end = total
	}
	if start < end {
		out.Items = all[start:end]
	}
	out.Total = total
	out.HasNext = page*pageSize < total
	return out, nil
}

func (p *Provider) lookup(ctx context.Context, id, entity string, limit int) ([]item, error) {
	params := url.Values{
		"id":     {id},
		"media":  {"podcast"},
		"entity": {entity},
		"lang":   {p.locale},
	}
	if limit > 0 {
		params.Set("limit", strconv.Itoa(limit))
	}
	var resp struct {
		Results []item `json:"results"`
	}
	if err := common.GetJSON(ctx, apiURL+"/lookup?"+params.Encode(), nil, &resp); err != nil {
		return nil, err
	}
	return resp.Results, nil
}

func (p *Provider) Details(ctx context.Context, lot media.Lot, identifier string) (media.Details, error) {
	var d media.Details
	id := strings.TrimSpace(identifier)
	if id == "" {
		return d, media.ErrNotFound
	}
	podcastResults, err := p.lookup(ctx, id, "podcast", 0)
	if err != nil {
		return d, err
	}
	if len(podcastResults) == 0 {
		return d, media.ErrNotFound
	}
	ht := podcastResults[0]

	episodeResults, err := p.lookup(ctx, id, "podcastEpisode", ht.TrackCount)
	if err != nil {
		return d, err
	}

	// The podcast's publish date is the last episode returned by lookup
	// (the API lists episodes newest first).
	publishDate := parseDate(ht.ReleaseDate)
	if n := len(episodeResults); n > 0 {
		if pd := parseDate(episodeResults[n-1].ReleaseDate); pd != "" {
			publishDate = pd
		}
	}

	d = media.Details{
		Lot:         media.Podcast,
		Source:      media.ITunes,
		Identifier:  id,
		Title:       ht.CollectionName,
		Description: common.StripHTML(ht.Description),
		PublishDate: publishDate,
		PublishYear: common.Year(publishDate),
		SourceURL:   fmt.Sprintf("https://podcasts.apple.com/%s/podcast/%s/id%s", p.country(), url.PathEscape(ht.CollectionName), url.PathEscape(id)),
	}
	if ht.ArtistName != "" {
		d.FreeCreators = append(d.FreeCreators, media.FreeCreator{Name: ht.ArtistName, Role: "Artist"})
	}
	seenGenre := map[string]bool{}
	for _, g := range ht.Genres {
		name := strings.TrimSpace(string(g))
		if name != "" && !seenGenre[name] {
			seenGenre[name] = true
			d.Genres = append(d.Genres, name)
		}
	}
	d.Images = artwork(ht)

	type episodeRow struct {
		id          string
		title       string
		description string
		image       string
		publishDate string
		published   time.Time
		runtime     int
	}
	var rows []episodeRow
	for _, r := range episodeResults {
		if r.WrapperType != "podcastEpisode" && r.Kind != "podcast-episode" {
			continue
		}
		if r.TrackID == 0 {
			continue
		}
		t, ok := parseTime(r.ReleaseDate)
		if !ok {
			continue
		}
		runtime := 0
		if r.TrackTimeMillis != nil {
			runtime = int(*r.TrackTimeMillis / 60000)
		}
		rows = append(rows, episodeRow{
			id:          strconv.FormatInt(r.TrackID, 10),
			title:       r.TrackName,
			description: r.Description,
			image:       r.ArtworkURL60,
			publishDate: t.UTC().Format("2006-01-02"),
			published:   t.UTC(),
			runtime:     runtime,
		})
	}
	sort.SliceStable(rows, func(i, j int) bool { return rows[i].published.After(rows[j].published) })
	for i, r := range rows {
		d.Specifics.PodcastEpisodes = append(d.Specifics.PodcastEpisodes, media.PodcastEpisode{
			Number:      len(rows) - i,
			ID:          r.id,
			Title:       r.title,
			PublishDate: r.publishDate,
			Runtime:     r.runtime,
			Overview:    common.StripHTML(r.description),
			Image:       r.image,
		})
	}
	totalEpisodes := ht.TrackCount
	if totalEpisodes < len(d.Specifics.PodcastEpisodes) {
		totalEpisodes = len(d.Specifics.PodcastEpisodes)
	}
	d.Specifics.TotalPodcastEpisodes = totalEpisodes
	return d, nil
}

func (p *Provider) country() string {
	if len(p.locale) == 2 {
		return p.locale
	}
	for _, sep := range []string{"_", "-"} {
		if i := strings.LastIndex(p.locale, sep); i >= 0 && i+1 < len(p.locale) {
			return p.locale[i+1:]
		}
	}
	return "us"
}

func parseTime(s string) (time.Time, bool) {
	s = strings.TrimSpace(s)
	if s == "" {
		return time.Time{}, false
	}
	if t, err := time.Parse(time.RFC3339, s); err == nil {
		return t, true
	}
	if d := datePrefix(s); d != "" {
		if t, err := time.Parse("2006-01-02", d); err == nil {
			return t, true
		}
	}
	return time.Time{}, false
}

func parseDate(s string) string {
	if t, ok := parseTime(s); ok {
		return t.UTC().Format("2006-01-02")
	}
	return ""
}

func datePrefix(s string) string {
	if len(s) < 10 || s[4] != '-' || s[7] != '-' {
		return ""
	}
	y, err1 := strconv.Atoi(s[:4])
	m, err2 := strconv.Atoi(s[5:7])
	d, err3 := strconv.Atoi(s[8:10])
	if err1 != nil || err2 != nil || err3 != nil {
		return ""
	}
	return common.Date(y, m, d)
}
