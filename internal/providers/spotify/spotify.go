// Package spotify provides music tracks from Spotify. It needs a client ID and
// secret: an access token is fetched with the client credentials grant and
// cached in memory until it expires.
package spotify

import (
	"context"
	"encoding/base64"
	"fmt"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/rurutheGeek/ikki/internal/media"
	"github.com/rurutheGeek/ikki/internal/providers/common"
)

const (
	tokenURL = "https://accounts.spotify.com/api/token"
	apiURL   = "https://api.spotify.com/v1"
	pageSize = 20
)

type Provider struct {
	clientID     string
	clientSecret string

	mu       sync.Mutex
	token    string
	expireAt time.Time
}

func New(clientID, clientSecret string) *Provider {
	return &Provider{clientID: clientID, clientSecret: clientSecret}
}

func (p *Provider) Source() media.Source { return media.Spotify }
func (p *Provider) Lots() []media.Lot    { return []media.Lot{media.Music} }

func (p *Provider) accessToken(ctx context.Context) (string, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.token != "" && time.Now().Before(p.expireAt) {
		return p.token, nil
	}
	creds := base64.StdEncoding.EncodeToString([]byte(p.clientID + ":" + p.clientSecret))
	headers := map[string]string{
		"Authorization": "Basic " + creds,
		"Content-Type":  "application/x-www-form-urlencoded",
	}
	var resp struct {
		AccessToken string `json:"access_token"`
		ExpiresIn   int    `json:"expires_in"`
	}
	if err := common.Do(ctx, "POST", tokenURL, headers, "grant_type=client_credentials", &resp); err != nil {
		return "", fmt.Errorf("spotify: token: %w", err)
	}
	if resp.AccessToken == "" {
		return "", fmt.Errorf("spotify: token: empty access token")
	}
	ttl := time.Duration(resp.ExpiresIn) * time.Second
	if ttl > time.Minute {
		ttl -= time.Minute
	}
	p.token, p.expireAt = resp.AccessToken, time.Now().Add(ttl)
	return p.token, nil
}

func (p *Provider) get(ctx context.Context, path string, params url.Values, out any) error {
	token, err := p.accessToken(ctx)
	if err != nil {
		return err
	}
	u := apiURL + path
	if len(params) > 0 {
		u += "?" + params.Encode()
	}
	return common.GetJSON(ctx, u, map[string]string{"Authorization": "Bearer " + token}, out)
}

type spotifyImage struct {
	URL    string `json:"url"`
	Width  int    `json:"width"`
	Height int    `json:"height"`
}

type externalURLs struct {
	Spotify string `json:"spotify"`
}

type spotifyArtist struct {
	ID           string         `json:"id"`
	Name         string         `json:"name"`
	Genres       []string       `json:"genres"`
	Images       []spotifyImage `json:"images"`
	ExternalURLs *externalURLs  `json:"external_urls"`
}

type spotifyAlbum struct {
	ID           string         `json:"id"`
	Name         string         `json:"name"`
	Images       []spotifyImage `json:"images"`
	Description  string         `json:"description"`
	TotalTracks  int            `json:"total_tracks"`
	ReleaseDate  string         `json:"release_date"`
	ExternalURLs *externalURLs  `json:"external_urls"`
	Tracks       *spotifyTracks `json:"tracks"`
}

type spotifyTrack struct {
	ID           string          `json:"id"`
	Name         string          `json:"name"`
	Explicit     bool            `json:"explicit"`
	Popularity   int             `json:"popularity"`
	DurationMS   int             `json:"duration_ms"`
	DiscNumber   int             `json:"disc_number"`
	TrackNumber  int             `json:"track_number"`
	Album        *spotifyAlbum   `json:"album"`
	Artists      []spotifyArtist `json:"artists"`
	ExternalURLs *externalURLs   `json:"external_urls"`
}

type spotifyTracks struct {
	Total int            `json:"total"`
	Items []spotifyTrack `json:"items"`
}

type spotifyAlbums struct {
	Total int            `json:"total"`
	Items []spotifyAlbum `json:"items"`
}

type spotifyArtists struct {
	Total int             `json:"total"`
	Items []spotifyArtist `json:"items"`
}

func orderedImages(images []spotifyImage) []string {
	sorted := append([]spotifyImage(nil), images...)
	sort.SliceStable(sorted, func(i, j int) bool {
		return sorted[i].Width*sorted[i].Height > sorted[j].Width*sorted[j].Height
	})
	var out []string
	seen := map[string]bool{}
	for _, img := range sorted {
		if img.URL == "" || seen[img.URL] {
			continue
		}
		seen[img.URL] = true
		out = append(out, img.URL)
	}
	return out
}

func firstImage(images []spotifyImage) string {
	if ordered := orderedImages(images); len(ordered) > 0 {
		return ordered[0]
	}
	return ""
}

func parseReleaseDate(s string) (string, int) {
	s = strings.TrimSpace(s)
	year := 0
	if len(s) >= 4 {
		if y, err := strconv.Atoi(s[:4]); err == nil {
			year = y
		}
	}
	date := ""
	if len(s) >= 10 {
		if t, err := time.Parse("2006-01-02", s[:10]); err == nil {
			date = t.Format("2006-01-02")
		}
	}
	return date, year
}

func (p *Provider) Search(ctx context.Context, lot media.Lot, query string, page int) (media.SearchResults, error) {
	var out media.SearchResults
	if page < 1 {
		page = 1
	}
	params := url.Values{
		"q":      {query},
		"type":   {"track"},
		"limit":  {strconv.Itoa(pageSize)},
		"offset": {strconv.Itoa((page - 1) * pageSize)},
	}
	var resp struct {
		Tracks spotifyTracks `json:"tracks"`
	}
	if err := p.get(ctx, "/search", params, &resp); err != nil {
		return out, err
	}
	for _, t := range resp.Tracks.Items {
		item := media.SearchItem{
			Lot:        lot,
			Source:     media.Spotify,
			Identifier: t.ID,
			Title:      t.Name,
		}
		if t.Album != nil {
			item.Image = firstImage(t.Album.Images)
			_, item.PublishYear = parseReleaseDate(t.Album.ReleaseDate)
		}
		out.Items = append(out.Items, item)
	}
	out.Total = resp.Tracks.Total
	out.HasNext = page*pageSize < resp.Tracks.Total
	return out, nil
}

func (p *Provider) Details(ctx context.Context, lot media.Lot, identifier string) (media.Details, error) {
	var d media.Details
	id := strings.TrimSpace(identifier)
	if id == "" {
		return d, media.ErrNotFound
	}
	var track spotifyTrack
	if err := p.get(ctx, "/tracks/"+url.PathEscape(id), nil, &track); err != nil {
		return d, err
	}
	if track.ID == "" && track.Name == "" {
		return d, media.ErrNotFound
	}
	d = media.Details{
		Lot:            lot,
		Source:         media.Spotify,
		Identifier:     id,
		Title:          track.Name,
		IsNSFW:         track.Explicit,
		ProviderRating: float64(track.Popularity),
		SourceURL:      "https://open.spotify.com/track/" + url.PathEscape(id),
	}
	if track.ExternalURLs != nil && track.ExternalURLs.Spotify != "" {
		d.SourceURL = track.ExternalURLs.Spotify
	}
	var album *spotifyAlbum
	if track.Album != nil {
		album = track.Album
		d.Images = orderedImages(album.Images)
		d.PublishDate, d.PublishYear = parseReleaseDate(album.ReleaseDate)
		d.Specifics.Album = album.Name
		if album.ID != "" {
			d.Groups = append(d.Groups, media.GroupRef{
				Source:     media.Spotify,
				Identifier: album.ID,
				Title:      album.Name,
				Images:     orderedImages(album.Images),
			})
		}
	}
	for _, artist := range track.Artists {
		if artist.Name == "" {
			continue
		}
		if artist.ID != "" {
			d.People = append(d.People, media.PersonRef{
				Source:     media.Spotify,
				Identifier: artist.ID,
				Name:       artist.Name,
				Role:       "Artist",
			})
		} else {
			d.FreeCreators = append(d.FreeCreators, media.FreeCreator{Name: artist.Name, Role: "Artist"})
		}
	}
	d.Specifics.ByVariousArtists = len(track.Artists) > 1
	if track.DurationMS > 0 {
		d.Specifics.Runtime = (track.DurationMS + 30000) / 60000
	}
	return d, nil
}

func (p *Provider) GroupDetails(ctx context.Context, lot media.Lot, identifier string) (media.GroupDetails, error) {
	var out media.GroupDetails
	id := strings.TrimSpace(identifier)
	if id == "" {
		return out, media.ErrNotFound
	}
	var album spotifyAlbum
	if err := p.get(ctx, "/albums/"+url.PathEscape(id), nil, &album); err != nil {
		return out, err
	}
	if album.ID == "" && album.Name == "" {
		return out, media.ErrNotFound
	}
	out = media.GroupDetails{
		Lot:         media.Music,
		Source:      media.Spotify,
		Identifier:  album.ID,
		Title:       album.Name,
		Description: common.StripHTML(album.Description),
		Images:      orderedImages(album.Images),
		SourceURL:   "https://open.spotify.com/album/" + url.PathEscape(album.ID),
	}
	if album.ExternalURLs != nil && album.ExternalURLs.Spotify != "" {
		out.SourceURL = album.ExternalURLs.Spotify
	}
	_, year := parseReleaseDate(album.ReleaseDate)
	cover := firstImage(album.Images)
	if album.Tracks != nil {
		for _, t := range album.Tracks.Items {
			out.Items = append(out.Items, media.SearchItem{
				Lot:         media.Music,
				Source:      media.Spotify,
				Identifier:  t.ID,
				Title:       t.Name,
				Image:       cover,
				PublishYear: year,
			})
		}
	}
	return out, nil
}

func (p *Provider) PersonDetails(ctx context.Context, identifier string) (media.PersonDetails, error) {
	var out media.PersonDetails
	id := strings.TrimSpace(identifier)
	if id == "" {
		return out, media.ErrNotFound
	}
	var artist spotifyArtist
	if err := p.get(ctx, "/artists/"+url.PathEscape(id), nil, &artist); err != nil {
		return out, err
	}
	if artist.ID == "" && artist.Name == "" {
		return out, media.ErrNotFound
	}
	out = media.PersonDetails{
		Source:     media.Spotify,
		Identifier: id,
		Name:       artist.Name,
		Images:     orderedImages(artist.Images),
		SourceURL:  "https://open.spotify.com/artist/" + url.PathEscape(id),
	}
	if artist.ExternalURLs != nil && artist.ExternalURLs.Spotify != "" {
		out.SourceURL = artist.ExternalURLs.Spotify
	}
	if len(artist.Genres) > 0 {
		out.Description = "Genres: " + strings.Join(artist.Genres, ", ")
	}
	var top struct {
		Tracks []spotifyTrack `json:"tracks"`
	}
	err := p.get(ctx, "/artists/"+url.PathEscape(id)+"/top-tracks", url.Values{"market": {"US"}}, &top)
	if err != nil && !strings.Contains(err.Error(), "403") {
		return out, err
	}
	for _, t := range top.Tracks {
		if t.ID == "" || t.Name == "" {
			continue
		}
		item := media.SearchItem{
			Lot:        media.Music,
			Source:     media.Spotify,
			Identifier: t.ID,
			Title:      t.Name,
		}
		if t.Album != nil {
			item.Image = firstImage(t.Album.Images)
			_, item.PublishYear = parseReleaseDate(t.Album.ReleaseDate)
		}
		out.Works = append(out.Works, media.PersonWork{Item: item, Role: "Artist"})
	}
	return out, nil
}
