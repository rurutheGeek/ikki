// Package vndb provides visual novels from VNDB (no key needed).
package vndb

import (
	"context"
	"math"
	"strconv"

	"github.com/rurutheGeek/ikki/internal/media"
	"github.com/rurutheGeek/ikki/internal/providers/common"
)

const endpoint = "https://api.vndb.org/kana"

const pageSize = 20

const metadataFieldsSmall = "title,image.url,released,screenshots.url,developers.name"

const metadataFields = metadataFieldsSmall + ",length_minutes,tags.name,developers.id,devstatus,description,rating"

type Provider struct{}

func New() *Provider { return &Provider{} }

func (p *Provider) Source() media.Source { return media.VNDB }
func (p *Provider) Lots() []media.Lot    { return []media.Lot{media.VisualNovel} }

type imageLink struct {
	URL string `json:"url"`
}

type named struct {
	Name string `json:"name"`
}

type developer struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

type itemResponse struct {
	ID            string      `json:"id"`
	Title         string      `json:"title"`
	Name          string      `json:"name"`
	DevStatus     *int        `json:"devstatus"`
	Rating        float64     `json:"rating"`
	Released      string      `json:"released"`
	Image         *imageLink  `json:"image"`
	LengthMinutes int         `json:"length_minutes"`
	Description   string      `json:"description"`
	Tags          []named     `json:"tags"`
	Screenshots   []imageLink `json:"screenshots"`
	Developers    []developer `json:"developers"`
}

func (i itemResponse) displayTitle() string {
	if i.Title != "" {
		return i.Title
	}
	return i.Name
}

type searchResponse struct {
	More    bool           `json:"more"`
	Count   int            `json:"count"`
	Results []itemResponse `json:"results"`
}

func (p *Provider) Search(ctx context.Context, lot media.Lot, query string, page int) (media.SearchResults, error) {
	var out media.SearchResults
	if page < 1 {
		page = 1
	}
	body := map[string]any{
		"page":    page,
		"count":   true,
		"results": pageSize,
		"fields":  metadataFieldsSmall,
		"filters": []any{"search", "=", query},
	}
	var resp searchResponse
	if err := common.Do(ctx, "POST", endpoint+"/vn", nil, body, &resp); err != nil {
		return out, err
	}
	for _, b := range resp.Results {
		images := collectImages(b)
		image := ""
		if len(images) > 0 {
			image = images[0]
		}
		out.Items = append(out.Items, media.SearchItem{
			Lot:         lot,
			Source:      media.VNDB,
			Identifier:  b.ID,
			Title:       b.displayTitle(),
			Image:       image,
			PublishYear: common.Year(b.Released),
		})
	}
	out.Total = resp.Count
	out.HasNext = resp.More
	return out, nil
}

func (p *Provider) Details(ctx context.Context, lot media.Lot, identifier string) (media.Details, error) {
	var d media.Details
	body := map[string]any{
		"count":   true,
		"fields":  metadataFields,
		"filters": []any{"id", "=", identifier},
	}
	var resp searchResponse
	if err := common.Do(ctx, "POST", endpoint+"/vn", nil, body, &resp); err != nil {
		return d, err
	}
	if len(resp.Results) == 0 {
		return d, media.ErrNotFound
	}
	item := resp.Results[len(resp.Results)-1]
	d = media.Details{
		Lot:              lot,
		Source:           media.VNDB,
		Identifier:       identifier,
		Title:            item.displayTitle(),
		Description:      common.StripHTML(item.Description),
		PublishYear:      common.Year(item.Released),
		PublishDate:      parseDate(item.Released),
		ProductionStatus: devStatus(item.DevStatus),
		ProviderRating:   roundRating(item.Rating),
		SourceURL:        "https://vndb.org/" + identifier,
		Images:           collectImages(item),
	}
	seenGenres := map[string]bool{}
	for _, t := range item.Tags {
		if t.Name == "" || seenGenres[t.Name] {
			continue
		}
		seenGenres[t.Name] = true
		d.Genres = append(d.Genres, t.Name)
	}
	seenPeople := map[string]bool{}
	for _, dev := range item.Developers {
		if dev.ID == "" || seenPeople[dev.ID] {
			continue
		}
		seenPeople[dev.ID] = true
		d.People = append(d.People, media.PersonRef{
			Source:     media.VNDB,
			Identifier: dev.ID,
			Name:       dev.Name,
			Role:       "Developer",
		})
	}
	d.Specifics.Length = item.LengthMinutes
	return d, nil
}

func (p *Provider) PersonDetails(ctx context.Context, identifier string) (media.PersonDetails, error) {
	var out media.PersonDetails
	body := map[string]any{
		"count":   true,
		"fields":  "id,name,description",
		"filters": []any{"id", "=", identifier},
	}
	var resp searchResponse
	if err := common.Do(ctx, "POST", endpoint+"/producer", nil, body, &resp); err != nil {
		return out, err
	}
	if len(resp.Results) == 0 {
		return out, media.ErrNotFound
	}
	item := resp.Results[len(resp.Results)-1]
	out = media.PersonDetails{
		Source:      media.VNDB,
		Identifier:  identifier,
		Name:        item.displayTitle(),
		Description: common.StripHTML(item.Description),
		SourceURL:   "https://vndb.org/" + identifier,
	}
	return out, nil
}

func collectImages(item itemResponse) []string {
	var images []string
	seen := map[string]bool{}
	add := func(u string) {
		if u == "" || seen[u] {
			return
		}
		seen[u] = true
		images = append(images, u)
	}
	if item.Image != nil {
		add(item.Image.URL)
	}
	for _, s := range item.Screenshots {
		add(s.URL)
	}
	return images
}

func devStatus(v *int) string {
	if v == nil {
		return ""
	}
	switch *v {
	case 0:
		return "Finished"
	case 1:
		return "In development"
	case 2:
		return "Cancelled"
	}
	return ""
}

// roundRating keeps VNDB's 0..100 rating as-is, rounded to 2 decimals.
func roundRating(v float64) float64 {
	if v <= 0 {
		return 0
	}
	return math.Round(v*100) / 100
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
