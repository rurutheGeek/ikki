// Package listennotes provides podcasts from the Listen Notes API.
// An API key is required.
package listennotes

import (
	"context"
	"fmt"
	"net/url"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/rurutheGeek/ikki/internal/media"
	"github.com/rurutheGeek/ikki/internal/providers/common"
)

const (
	defaultBaseURL = "https://listen-api.listennotes.com/api/v2"
	pageSize       = 20
)

type Provider struct {
	apiKey  string
	baseURL string

	mu     sync.Mutex
	genres map[int]string
}

// New returns a Listen Notes provider using apiKey.
func New(apiKey string) *Provider {
	base := strings.TrimRight(strings.TrimSpace(os.Getenv("LISTENNOTES_API_URL")), "/")
	if base == "" {
		base = defaultBaseURL
	}
	return &Provider{apiKey: apiKey, baseURL: base}
}

func (p *Provider) Source() media.Source { return media.ListenNotes }
func (p *Provider) Lots() []media.Lot    { return []media.Lot{media.Podcast} }

func (p *Provider) headers() map[string]string {
	return map[string]string{"X-ListenAPI-Key": p.apiKey}
}

func (p *Provider) get(ctx context.Context, endpoint string, out any) error {
	return common.GetJSON(ctx, p.baseURL+endpoint, p.headers(), out)
}

type searchResult struct {
	ID                string `json:"id"`
	Image             string `json:"image"`
	TitleOriginal     string `json:"title_original"`
	EarliestPubDateMs int64  `json:"earliest_pub_date_ms"`
}

func (p *Provider) Search(ctx context.Context, lot media.Lot, query string, page int) (media.SearchResults, error) {
	var out media.SearchResults
	if page < 1 {
		page = 1
	}
	// The API returns at most 10 results per request, so a 20 item page
	// takes up to two requests chained by next_offset.
	offset := (page - 1) * pageSize
	total := 0
	hasNext := false
	for len(out.Items) < pageSize {
		params := url.Values{
			"q":         {query},
			"type":      {"podcast"},
			"offset":    {strconv.Itoa(offset)},
			"page_size": {"10"},
		}
		var resp struct {
			Total      int            `json:"total"`
			NextOffset *int           `json:"next_offset"`
			Results    []searchResult `json:"results"`
		}
		if err := p.get(ctx, "/search?"+params.Encode(), &resp); err != nil {
			return out, err
		}
		total = resp.Total
		for _, r := range resp.Results {
			out.Items = append(out.Items, media.SearchItem{
				Lot:         media.Podcast,
				Source:      media.ListenNotes,
				Identifier:  r.ID,
				Title:       r.TitleOriginal,
				Image:       r.Image,
				PublishYear: yearFromMs(r.EarliestPubDateMs),
			})
		}
		next := resp.NextOffset
		if len(resp.Results) == 0 || next == nil || *next <= offset {
			hasNext = false
			break
		}
		hasNext = true
		offset = *next
		if len(out.Items) >= pageSize {
			break
		}
	}
	if len(out.Items) > pageSize {
		out.Items = out.Items[:pageSize]
	}
	out.Total = total
	out.HasNext = hasNext
	return out, nil
}

type episode struct {
	ID             string `json:"id"`
	Title          string `json:"title"`
	Description    string `json:"description"`
	PubDateMs      int64  `json:"pub_date_ms"`
	AudioLengthSec int    `json:"audio_length_sec"`
	Image          string `json:"image"`
	Thumbnail      string `json:"thumbnail"`
}

type podcast struct {
	ID                 string    `json:"id"`
	Title              string    `json:"title"`
	GenreIDs           []int     `json:"genre_ids"`
	Image              string    `json:"image"`
	Thumbnail          string    `json:"thumbnail"`
	TotalEpisodes      int       `json:"total_episodes"`
	Publisher          string    `json:"publisher"`
	Description        string    `json:"description"`
	Episodes           []episode `json:"episodes"`
	ListenScore        float64   `json:"listen_score"`
	ExplicitContent    bool      `json:"explicit_content"`
	EarliestPubDateMs  int64     `json:"earliest_pub_date_ms"`
	NextEpisodePubDate *int64    `json:"next_episode_pub_date"`
	ITunesID           int64     `json:"itunes_id"`
}

func (p *Provider) fetchPodcast(ctx context.Context, id string, nextEpisodePubDate int64) (podcast, error) {
	var out podcast
	params := url.Values{"sort": {"oldest_first"}}
	if nextEpisodePubDate > 0 {
		params.Set("next_episode_pub_date", strconv.FormatInt(nextEpisodePubDate, 10))
	}
	if err := p.get(ctx, "/podcasts/"+url.PathEscape(id)+"?"+params.Encode(), &out); err != nil {
		return out, err
	}
	return out, nil
}

func (p *Provider) getGenres(ctx context.Context) (map[int]string, error) {
	p.mu.Lock()
	if p.genres != nil {
		g := p.genres
		p.mu.Unlock()
		return g, nil
	}
	p.mu.Unlock()
	var resp struct {
		Genres []struct {
			ID   int    `json:"id"`
			Name string `json:"name"`
		} `json:"genres"`
	}
	if err := p.get(ctx, "/genres", &resp); err != nil {
		return nil, err
	}
	m := make(map[int]string, len(resp.Genres))
	for _, g := range resp.Genres {
		m[g.ID] = g.Name
	}
	p.mu.Lock()
	p.genres = m
	p.mu.Unlock()
	return m, nil
}

func (p *Provider) Details(ctx context.Context, lot media.Lot, identifier string) (media.Details, error) {
	var d media.Details
	id := strings.TrimSpace(identifier)
	if id == "" {
		return d, media.ErrNotFound
	}
	first, err := p.fetchPodcast(ctx, id, 0)
	if err != nil {
		return d, err
	}
	if first.ID == "" && first.Title == "" {
		return d, media.ErrNotFound
	}
	genreMap, err := p.getGenres(ctx)
	if err != nil {
		return d, err
	}

	date := dateFromMs(first.EarliestPubDateMs)
	d = media.Details{
		Lot:            media.Podcast,
		Source:         media.ListenNotes,
		Identifier:     id,
		Title:          first.Title,
		Description:    common.StripHTML(first.Description),
		PublishDate:    date,
		PublishYear:    common.Year(date),
		IsNSFW:         first.ExplicitContent,
		ProviderRating: first.ListenScore,
		SourceURL:      fmt.Sprintf("https://www.listennotes.com/podcasts/%s-%s", url.PathEscape(first.Title), url.PathEscape(id)),
	}
	if first.Publisher != "" {
		d.FreeCreators = append(d.FreeCreators, media.FreeCreator{Name: first.Publisher, Role: "Publishing"})
	}
	seenGenres := map[string]bool{}
	for _, gid := range first.GenreIDs {
		name := genreMap[gid]
		if name != "" && !seenGenres[name] {
			seenGenres[name] = true
			d.Genres = append(d.Genres, name)
		}
	}
	seenImages := map[string]bool{}
	for _, img := range []string{first.Image, first.Thumbnail} {
		if img != "" && !seenImages[img] {
			seenImages[img] = true
			d.Images = append(d.Images, img)
		}
	}
	if first.ITunesID > 0 {
		d.ExternalIDs = map[string]string{"itunes": strconv.FormatInt(first.ITunesID, 10)}
	}

	episodes := first.Episodes
	total := first.TotalEpisodes
	next := first.NextEpisodePubDate
	for len(episodes) < total && next != nil && *next > 0 {
		page, err := p.fetchPodcast(ctx, id, *next)
		if err != nil {
			return d, err
		}
		if len(page.Episodes) == 0 {
			break
		}
		episodes = append(episodes, page.Episodes...)
		if page.NextEpisodePubDate == nil || *page.NextEpisodePubDate == *next {
			break
		}
		next = page.NextEpisodePubDate
	}
	for i, e := range episodes {
		img := e.Thumbnail
		if img == "" {
			img = e.Image
		}
		d.Specifics.PodcastEpisodes = append(d.Specifics.PodcastEpisodes, media.PodcastEpisode{
			Number:      i + 1,
			ID:          e.ID,
			Title:       e.Title,
			PublishDate: dateFromMs(e.PubDateMs),
			Runtime:     e.AudioLengthSec / 60,
			Overview:    common.StripHTML(e.Description),
			Image:       img,
		})
	}
	totalEpisodes := total
	if totalEpisodes < len(d.Specifics.PodcastEpisodes) {
		totalEpisodes = len(d.Specifics.PodcastEpisodes)
	}
	d.Specifics.TotalPodcastEpisodes = totalEpisodes

	var recs struct {
		Recommendations []struct {
			ID        string `json:"id"`
			Title     string `json:"title"`
			Thumbnail string `json:"thumbnail"`
		} `json:"recommendations"`
	}
	if err := p.get(ctx, "/podcasts/"+url.PathEscape(id)+"/recommendations", &recs); err != nil {
		return d, err
	}
	for _, r := range recs.Recommendations {
		if r.ID == "" {
			continue
		}
		d.Suggestions = append(d.Suggestions, media.SearchItem{
			Lot:        media.Podcast,
			Source:     media.ListenNotes,
			Identifier: r.ID,
			Title:      r.Title,
			Image:      r.Thumbnail,
		})
	}
	return d, nil
}

func dateFromMs(ms int64) string {
	if ms <= 0 {
		return ""
	}
	return time.UnixMilli(ms).UTC().Format("2006-01-02")
}

func yearFromMs(ms int64) int {
	if ms <= 0 {
		return 0
	}
	return time.UnixMilli(ms).UTC().Year()
}
