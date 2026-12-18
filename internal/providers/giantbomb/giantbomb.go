// Package giantbomb provides video games from Giant Bomb. An API key is
// required.
package giantbomb

import (
	"context"
	"fmt"
	"net/url"
	"sort"
	"strconv"
	"strings"

	"github.com/rurutheGeek/ikki/internal/media"
	"github.com/rurutheGeek/ikki/internal/providers/common"
)

const (
	endpoint = "https://www.giantbomb.com/api"
	pageSize = 20
)

type Provider struct {
	apiKey string
}

func New(apiKey string) *Provider { return &Provider{apiKey: apiKey} }

func (p *Provider) Source() media.Source { return media.GiantBomb }
func (p *Provider) Lots() []media.Lot    { return []media.Lot{media.VideoGame} }

type image struct {
	IconURL        string `json:"icon_url"`
	TinyURL        string `json:"tiny_url"`
	SmallURL       string `json:"small_url"`
	SuperURL       string `json:"super_url"`
	ThumbURL       string `json:"thumb_url"`
	ScreenURL      string `json:"screen_url"`
	MediumURL      string `json:"medium_url"`
	OriginalURL    string `json:"original_url"`
	ScreenLargeURL string `json:"screen_large_url"`
}

type resource struct {
	GUID           string     `json:"guid"`
	Name           string     `json:"name"`
	Deck           string     `json:"deck"`
	Description    string     `json:"description"`
	Image          *image     `json:"image"`
	APIDetailURL   string     `json:"api_detail_url"`
	SiteDetailURL  string     `json:"site_detail_url"`
	Founded        int        `json:"founded"`
	BirthDate      string     `json:"birth_date"`
	OriginalDate   string     `json:"original_release_date"`
	Genres         []resource `json:"genres"`
	Themes         []resource `json:"themes"`
	People         []resource `json:"people"`
	Platforms      []resource `json:"platforms"`
	Developers     []resource `json:"developers"`
	Publishers     []resource `json:"publishers"`
	Franchises     []resource `json:"franchises"`
	SimilarGames   []resource `json:"similar_games"`
	DevelopedGames []resource `json:"developed_games"`
	PublishedGames []resource `json:"published_games"`
	Games          []resource `json:"games"`
}

type searchResponse struct {
	Error                string     `json:"error"`
	Results              []resource `json:"results"`
	NumberOfTotalResults int        `json:"number_of_total_results"`
	NumberOfPageResults  int        `json:"number_of_page_results"`
	Offset               int        `json:"offset"`
}

type detailsResponse struct {
	Error   string   `json:"error"`
	Results resource `json:"results"`
}

// get calls an API path with the key and json format added.
func (p *Provider) get(ctx context.Context, path string, params url.Values, out any) error {
	q := url.Values{"api_key": {p.apiKey}, "format": {"json"}}
	for k, v := range params {
		q[k] = v
	}
	return common.GetJSON(ctx, endpoint+path+"?"+q.Encode(), nil, out)
}

func (p *Provider) search(ctx context.Context, resourceType, query string, page int) (searchResponse, error) {
	var resp searchResponse
	if page < 1 {
		page = 1
	}
	params := url.Values{
		"query":     {query},
		"resources": {resourceType},
		"limit":     {strconv.Itoa(pageSize)},
		"offset":    {strconv.Itoa((page - 1) * pageSize)},
	}
	if err := p.get(ctx, "/search/", params, &resp); err != nil {
		return resp, err
	}
	if resp.Error != "" && resp.Error != "OK" {
		return resp, errAPI(resp.Error)
	}
	return resp, nil
}

func (p *Provider) Search(ctx context.Context, lot media.Lot, query string, page int) (media.SearchResults, error) {
	var out media.SearchResults
	resp, err := p.search(ctx, "game", query, page)
	if err != nil {
		return out, err
	}
	for _, g := range resp.Results {
		id := guid(g)
		if id == "" || g.Name == "" {
			continue
		}
		out.Items = append(out.Items, media.SearchItem{
			Lot:         lot,
			Source:      media.GiantBomb,
			Identifier:  id,
			Title:       g.Name,
			Image:       firstImage(g.Image),
			PublishYear: common.Year(g.OriginalDate),
		})
	}
	out.Total = resp.NumberOfTotalResults
	out.HasNext = resp.Offset+resp.NumberOfPageResults < resp.NumberOfTotalResults
	return out, nil
}

func (p *Provider) Details(ctx context.Context, lot media.Lot, identifier string) (media.Details, error) {
	var d media.Details
	var resp detailsResponse
	if err := p.get(ctx, "/game/"+url.PathEscape(identifier)+"/", nil, &resp); err != nil {
		return d, err
	}
	if resp.Error != "" && resp.Error != "OK" {
		return d, errAPI(resp.Error)
	}
	g := resp.Results
	if g.Name == "" {
		return d, media.ErrNotFound
	}
	d = media.Details{
		Lot:         lot,
		Source:      media.GiantBomb,
		Identifier:  identifier,
		Title:       g.Name,
		Description: combine(g.Deck, g.Description),
		PublishYear: common.Year(g.OriginalDate),
		PublishDate: date(g.OriginalDate),
		SourceURL:   g.SiteDetailURL,
		Images:      images(g.Image),
	}
	seenGenres := map[string]bool{}
	for _, r := range append(append([]resource{}, g.Genres...), g.Themes...) {
		if r.Name == "" || seenGenres[r.Name] {
			continue
		}
		seenGenres[r.Name] = true
		d.Genres = append(d.Genres, r.Name)
	}
	seenPeople := map[string]bool{}
	addPeople := func(rs []resource, role, prefix string) {
		for _, r := range rs {
			id := guid(r)
			if id == "" || r.Name == "" || seenPeople[prefix+id] {
				continue
			}
			seenPeople[prefix+id] = true
			d.People = append(d.People, media.PersonRef{
				Source:     media.GiantBomb,
				Identifier: prefix + ":" + id,
				Name:       r.Name,
				Role:       role,
			})
		}
	}
	addPeople(g.Developers, "Developer", "company")
	addPeople(g.Publishers, "Publisher", "company")
	addPeople(g.People, "Person", "person")
	for _, f := range g.Franchises {
		id := guid(f)
		if id == "" || f.Name == "" {
			continue
		}
		d.Groups = append(d.Groups, media.GroupRef{
			Source:     media.GiantBomb,
			Identifier: id,
			Title:      f.Name,
		})
	}
	for _, s := range g.SimilarGames {
		id := guid(s)
		if id == "" || s.Name == "" {
			continue
		}
		d.Suggestions = append(d.Suggestions, media.SearchItem{
			Lot:        media.VideoGame,
			Source:     media.GiantBomb,
			Identifier: id,
			Title:      s.Name,
			Image:      firstImage(s.Image),
		})
	}
	d.Specifics.Platforms = names(g.Platforms)
	return d, nil
}

func (p *Provider) GroupDetails(ctx context.Context, lot media.Lot, identifier string) (media.GroupDetails, error) {
	var out media.GroupDetails
	var resp detailsResponse
	if err := p.get(ctx, "/franchise/"+url.PathEscape(identifier)+"/", nil, &resp); err != nil {
		return out, err
	}
	if resp.Error != "" && resp.Error != "OK" {
		return out, errAPI(resp.Error)
	}
	f := resp.Results
	if f.Name == "" {
		return out, media.ErrNotFound
	}
	out = media.GroupDetails{
		Lot:         media.VideoGame,
		Source:      media.GiantBomb,
		Identifier:  identifier,
		Title:       f.Name,
		Description: combine(f.Deck, f.Description),
		Images:      images(f.Image),
		SourceURL:   f.SiteDetailURL,
	}
	for _, g := range f.Games {
		id := guid(g)
		if id == "" || g.Name == "" {
			continue
		}
		out.Items = append(out.Items, media.SearchItem{
			Lot:        media.VideoGame,
			Source:     media.GiantBomb,
			Identifier: id,
			Title:      g.Name,
			Image:      firstImage(g.Image),
		})
	}
	return out, nil
}

func (p *Provider) PersonDetails(ctx context.Context, identifier string) (media.PersonDetails, error) {
	var out media.PersonDetails
	kind, id, ok := strings.Cut(identifier, ":")
	if !ok {
		kind, id = "person", identifier
	}
	if id == "" || (kind != "company" && kind != "person") {
		return out, media.ErrNotFound
	}
	var resp detailsResponse
	if err := p.get(ctx, "/"+kind+"/"+url.PathEscape(id)+"/", nil, &resp); err != nil {
		return out, err
	}
	if resp.Error != "" && resp.Error != "OK" {
		return out, errAPI(resp.Error)
	}
	r := resp.Results
	if r.Name == "" {
		return out, media.ErrNotFound
	}
	out = media.PersonDetails{
		Source:      media.GiantBomb,
		Identifier:  identifier,
		Name:        r.Name,
		Description: combine(r.Deck, r.Description),
		Images:      images(r.Image),
		SourceURL:   r.SiteDetailURL,
	}
	if kind == "company" {
		if r.Founded > 0 {
			out.BirthDate = strconv.Itoa(r.Founded) + "-01-01"
		}
	} else {
		out.BirthDate = date(r.BirthDate)
	}
	seen := map[string]bool{}
	addWorks := func(rs []resource, role string) {
		for _, g := range rs {
			id := guid(g)
			if id == "" || g.Name == "" || seen[id] {
				continue
			}
			seen[id] = true
			out.Works = append(out.Works, media.PersonWork{
				Item: media.SearchItem{
					Lot:        media.VideoGame,
					Source:     media.GiantBomb,
					Identifier: id,
					Title:      g.Name,
					Image:      firstImage(g.Image),
				},
				Role: role,
			})
		}
	}
	if kind == "company" {
		addWorks(r.DevelopedGames, "Developer")
		addWorks(r.PublishedGames, "Publisher")
	} else {
		addWorks(r.Games, "Person")
	}
	return out, nil
}

// guid returns the resource identifier: its guid, or the last segment of its
// API URL.
func guid(r resource) string {
	if r.GUID != "" {
		return r.GUID
	}
	u := strings.TrimRight(r.APIDetailURL, "/")
	if i := strings.LastIndex(u, "/"); i >= 0 {
		return u[i+1:]
	}
	return ""
}

// images lists the URLs of one image, biggest first.
func images(i *image) []string {
	if i == nil {
		return nil
	}
	var out []string
	seen := map[string]bool{}
	for _, u := range []string{i.OriginalURL, i.SuperURL, i.MediumURL, i.ScreenLargeURL, i.ScreenURL,
		i.SmallURL, i.ThumbURL, i.IconURL, i.TinyURL} {
		if u != "" && !seen[u] {
			seen[u] = true
			out = append(out, u)
		}
	}
	return out
}

func firstImage(i *image) string {
	if all := images(i); len(all) > 0 {
		return all[0]
	}
	return ""
}

// names returns the sorted, unique names of some resources.
func names(rs []resource) []string {
	var out []string
	seen := map[string]bool{}
	for _, r := range rs {
		if r.Name != "" && !seen[r.Name] {
			seen[r.Name] = true
			out = append(out, r.Name)
		}
	}
	sort.Strings(out)
	return out
}

// combine joins the deck and the description as plain text.
func combine(deck, description string) string {
	deck, description = common.StripHTML(deck), common.StripHTML(description)
	switch {
	case deck == "":
		return description
	case description == "":
		return deck
	}
	return deck + "\n\n" + description
}

// date keeps a YYYY-MM-DD date and drops anything else.
func date(s string) string {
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

func errAPI(msg string) error {
	return fmt.Errorf("giantbomb: %s", msg)
}
