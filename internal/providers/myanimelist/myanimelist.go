// Package myanimelist provides anime and manga from MyAnimeList (needs a client ID).
package myanimelist

import (
	"context"
	"math"
	"net/url"
	"strconv"
	"strings"

	"github.com/rurutheGeek/ikki/internal/media"
	"github.com/rurutheGeek/ikki/internal/providers/common"
)

var endpoint = "https://api.myanimelist.net/v2" // variable for tests

const searchFields = "start_date"

const detailsFields = "alternative_titles,start_date,end_date,synopsis,genres,status,num_episodes,num_volumes,num_chapters," +
	"average_episode_duration,studios,authors{first_name,last_name},pictures,recommendations,related_manga,related_anime,mean,nsfw"

type Provider struct {
	ClientID string
}

func New(clientID string) *Provider { return &Provider{ClientID: clientID} }

func (p *Provider) Source() media.Source { return media.MyAnimeList }
func (p *Provider) Lots() []media.Lot    { return []media.Lot{media.Anime, media.Manga} }

func mediaType(l media.Lot) string {
	if l == media.Manga {
		return "manga"
	}
	return "anime"
}

type itemImage struct {
	Large string `json:"large"`
}

type malNode struct {
	ID              int64      `json:"id"`
	Title           string     `json:"title"`
	NSFW            string     `json:"nsfw"`
	Mean            float64    `json:"mean"`
	Status          string     `json:"status"`
	MainPicture     itemImage  `json:"main_picture"`
	NumVolumes      int        `json:"num_volumes"`
	Synopsis        string     `json:"synopsis"`
	NumEpisodes     int        `json:"num_episodes"`
	NumChapters     int        `json:"num_chapters"`
	StartDate       string     `json:"start_date"`
	EndDate         string     `json:"end_date"`
	Genres          []named    `json:"genres"`
	RelatedAnime    []itemData `json:"related_anime"`
	RelatedManga    []itemData `json:"related_manga"`
	Recommendations []itemData `json:"recommendations"`
	AltTitles       struct {
		En string `json:"en"`
		Ja string `json:"ja"`
	} `json:"alternative_titles"`
	AvgEpisodeSecs int         `json:"average_episode_duration"`
	Studios        []named     `json:"studios"`
	Pictures       []itemImage `json:"pictures"`
	Authors        []struct {
		Node struct {
			FirstName string `json:"first_name"`
			LastName  string `json:"last_name"`
		} `json:"node"`
		Role string `json:"role"`
	} `json:"authors"`
}

type named struct {
	Name string `json:"name"`
}

type itemData struct {
	Node malNode `json:"node"`
}

type searchResponse struct {
	Data   []itemData `json:"data"`
	Paging struct {
		Next string `json:"next"`
	} `json:"paging"`
}

func (p *Provider) headers() map[string]string {
	return map[string]string{"x-mal-client-id": p.ClientID}
}

func (p *Provider) Search(ctx context.Context, lot media.Lot, query string, page int) (media.SearchResults, error) {
	var out media.SearchResults
	if page < 1 {
		page = 1
	}
	const pageSize = 20
	if len([]rune(strings.TrimSpace(query))) < 3 {
		// MAL rejects queries shorter than three characters
		return out, nil
	}
	q := url.Values{}
	q.Set("q", query)
	q.Set("fields", searchFields)
	q.Set("offset", strconv.Itoa((page-1)*pageSize))
	q.Set("limit", strconv.Itoa(pageSize))
	u := endpoint + "/" + mediaType(lot) + "?" + q.Encode()
	var resp searchResponse
	if err := common.GetJSON(ctx, u, p.headers(), &resp); err != nil {
		return out, err
	}
	out.HasNext = resp.Paging.Next != ""
	out.Total = (page-1)*pageSize + len(resp.Data) // MAL does not report a total
	for _, d := range resp.Data {
		n := d.Node
		out.Items = append(out.Items, media.SearchItem{
			Lot:         lot,
			Source:      media.MyAnimeList,
			Identifier:  strconv.FormatInt(n.ID, 10),
			Title:       n.Title,
			Image:       n.MainPicture.Large,
			PublishYear: common.Year(n.StartDate),
		})
	}
	return out, nil
}

func (p *Provider) Details(ctx context.Context, lot media.Lot, identifier string) (media.Details, error) {
	var d media.Details
	q := url.Values{}
	q.Set("fields", detailsFields)
	u := endpoint + "/" + mediaType(lot) + "/" + url.PathEscape(identifier) + "?" + q.Encode()
	var m malNode
	if err := common.GetJSON(ctx, u, p.headers(), &m); err != nil {
		return d, err
	}
	title := m.Title
	if title == "" {
		title = identifier
	}
	d = media.Details{
		Lot:              lot,
		Source:           media.MyAnimeList,
		Identifier:       identifier,
		Title:            title,
		Description:      common.StripHTML(m.Synopsis),
		PublishYear:      common.Year(m.StartDate),
		PublishDate:      parseDate(m.StartDate),
		ProductionStatus: titleCase(m.Status),
		ProviderRating:   normalizeRating(m.Mean),
		IsNSFW:           m.NSFW != "" && m.NSFW != "white",
		SourceURL:        "https://myanimelist.net/" + mediaType(lot) + "/" + identifier + "/" + url.PathEscape(title),
	}
	if m.AltTitles.Ja != "" && m.AltTitles.Ja != title {
		d.OriginalTitle = m.AltTitles.Ja
	}
	if m.MainPicture.Large != "" {
		d.Images = append(d.Images, m.MainPicture.Large)
	}
	for _, pic := range m.Pictures {
		if pic.Large != "" && pic.Large != m.MainPicture.Large {
			d.Images = append(d.Images, pic.Large)
		}
	}
	for _, st := range m.Studios {
		d.FreeCreators = append(d.FreeCreators, media.FreeCreator{Name: st.Name, Role: "Studio"})
	}
	for _, a := range m.Authors {
		name := strings.TrimSpace(a.Node.FirstName + " " + a.Node.LastName)
		if name != "" {
			d.FreeCreators = append(d.FreeCreators, media.FreeCreator{Name: name, Role: a.Role})
		}
	}
	for _, g := range m.Genres {
		if g.Name != "" {
			d.Genres = append(d.Genres, g.Name)
		}
	}
	sp := &d.Specifics
	if lot == media.Anime {
		sp.Episodes = m.NumEpisodes
		if m.AvgEpisodeSecs > 0 && m.NumEpisodes > 0 {
			sp.Runtime = m.NumEpisodes * m.AvgEpisodeSecs / 60
		}
	} else {
		if m.NumVolumes > 0 {
			sp.Volumes = m.NumVolumes
		}
		if m.NumChapters > 0 {
			sp.Chapters = float64(m.NumChapters)
		}
	}
	// related and recommended works
	for _, rel := range m.RelatedAnime {
		d.Suggestions = append(d.Suggestions, suggestion(media.Anime, rel.Node))
	}
	for _, rel := range m.RelatedManga {
		d.Suggestions = append(d.Suggestions, suggestion(media.Manga, rel.Node))
	}
	for _, rel := range m.Recommendations {
		d.Suggestions = append(d.Suggestions, suggestion(lot, rel.Node))
	}
	return d, nil
}

func suggestion(lot media.Lot, n malNode) media.SearchItem {
	return media.SearchItem{
		Lot:         lot,
		Source:      media.MyAnimeList,
		Identifier:  strconv.FormatInt(n.ID, 10),
		Title:       n.Title,
		Image:       n.MainPicture.Large,
		PublishYear: common.Year(n.StartDate),
	}
}

// normalizeRating converts MAL's 0..10 mean to 0..100.
func normalizeRating(v float64) float64 {
	if v <= 0 {
		return 0
	}
	return math.Round(v*1000) / 100
}

// parseDate turns a YYYY-MM-DD string into a valid date or "".
func parseDate(s string) string {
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

func titleCase(s string) string {
	if s == "" {
		return ""
	}
	words := strings.Fields(strings.ReplaceAll(strings.ToLower(s), "_", " "))
	for i, w := range words {
		words[i] = strings.ToUpper(w[:1]) + w[1:]
	}
	return strings.Join(words, " ")
}
