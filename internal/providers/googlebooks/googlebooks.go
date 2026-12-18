// Package googlebooks provides books from Google Books.
// The API key is optional; the provider works without one.
package googlebooks

import (
	"context"
	"net/url"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/rurutheGeek/ikki/internal/media"
	"github.com/rurutheGeek/ikki/internal/providers/common"
)

const (
	endpoint = "https://www.googleapis.com/books/v1/volumes"
	pageSize = 20
)

type Provider struct {
	apiKey string
}

// New creates a Google Books provider. apiKey may be empty.
func New(apiKey string) *Provider { return &Provider{apiKey: apiKey} }

func (p *Provider) Source() media.Source { return media.GoogleBooks }
func (p *Provider) Lots() []media.Lot    { return []media.Lot{media.Book} }

func (p *Provider) headers() map[string]string {
	if p.apiKey == "" {
		return nil
	}
	return map[string]string{"x-goog-api-key": p.apiKey}
}

type imageLinks struct {
	Small          string `json:"small"`
	Large          string `json:"large"`
	Medium         string `json:"medium"`
	Thumbnail      string `json:"thumbnail"`
	ExtraLarge     string `json:"extraLarge"`
	SmallThumbnail string `json:"smallThumbnail"`
}

// images returns cover URLs, biggest first.
func (l *imageLinks) images() []string {
	if l == nil {
		return nil
	}
	ordered := []string{l.ExtraLarge, l.Large, l.Medium, l.Small, l.Thumbnail, l.SmallThumbnail}
	var out []string
	seen := map[string]bool{}
	for _, s := range ordered {
		if s != "" && !seen[s] {
			seen[s] = true
			out = append(out, s)
		}
	}
	return out
}

type volumeInfo struct {
	Title         string      `json:"title"`
	PageCount     int         `json:"pageCount"`
	Publisher     string      `json:"publisher"`
	Description   string      `json:"description"`
	Authors       []string    `json:"authors"`
	MainCategory  string      `json:"mainCategory"`
	PublishedDate string      `json:"publishedDate"`
	Categories    []string    `json:"categories"`
	AverageRating float64     `json:"averageRating"`
	ImageLinks    *imageLinks `json:"imageLinks"`
}

type volume struct {
	ID         string     `json:"id"`
	VolumeInfo volumeInfo `json:"volumeInfo"`
}

type searchResponse struct {
	TotalItems int      `json:"totalItems"`
	Items      []volume `json:"items"`
}

func (p *Provider) Search(ctx context.Context, lot media.Lot, query string, page int) (media.SearchResults, error) {
	var out media.SearchResults
	if page < 1 {
		page = 1
	}
	params := url.Values{
		"printType":  {"books"},
		"startIndex": {strconv.Itoa((page - 1) * pageSize)},
		"maxResults": {strconv.Itoa(pageSize)},
		"q":          {"intitle:" + query},
	}
	var resp searchResponse
	if err := common.GetJSON(ctx, endpoint+"?"+params.Encode(), p.headers(), &resp); err != nil {
		return out, err
	}
	for _, v := range resp.Items {
		item := media.SearchItem{
			Lot:         media.Book,
			Source:      media.GoogleBooks,
			Identifier:  v.ID,
			Title:       v.VolumeInfo.Title,
			PublishYear: yearOf(v.VolumeInfo.PublishedDate),
		}
		if imgs := v.VolumeInfo.ImageLinks.images(); len(imgs) > 0 {
			item.Image = imgs[0]
		}
		out.Items = append(out.Items, item)
	}
	out.Total = resp.TotalItems
	out.HasNext = page*pageSize < resp.TotalItems
	return out, nil
}

func (p *Provider) Details(ctx context.Context, lot media.Lot, identifier string) (media.Details, error) {
	var d media.Details
	var v volume
	if err := common.GetJSON(ctx, endpoint+"/"+url.PathEscape(identifier), p.headers(), &v); err != nil {
		return d, err
	}
	vi := v.VolumeInfo
	d = media.Details{
		Lot:            media.Book,
		Source:         media.GoogleBooks,
		Identifier:     identifier,
		Title:          vi.Title,
		Description:    common.StripHTML(vi.Description),
		PublishYear:    yearOf(vi.PublishedDate),
		ProviderRating: vi.AverageRating * 20,
		Images:         vi.ImageLinks.images(),
		SourceURL:      "https://books.google.com/books?id=" + url.QueryEscape(identifier),
	}
	d.PublishDate = fullDate(vi.PublishedDate)
	d.Specifics.Pages = vi.PageCount

	for _, a := range vi.Authors {
		if a != "" {
			d.FreeCreators = append(d.FreeCreators, media.FreeCreator{Name: a, Role: "Author"})
		}
	}
	if vi.Publisher != "" {
		d.FreeCreators = append(d.FreeCreators, media.FreeCreator{Name: vi.Publisher, Role: "Publisher"})
	}

	seen := map[string]bool{}
	addGenre := func(g string) {
		g = strings.TrimSpace(g)
		if g != "" && !seen[g] {
			seen[g] = true
			d.Genres = append(d.Genres, g)
		}
	}
	for _, c := range vi.Categories {
		for _, part := range strings.Split(c, " / ") {
			addGenre(titleCase(part))
		}
	}
	if vi.MainCategory != "" {
		addGenre(vi.MainCategory)
	}
	return d, nil
}

func yearOf(date string) int {
	if len(date) < 4 {
		return 0
	}
	y, err := strconv.Atoi(date[:4])
	if err != nil || y <= 0 {
		return 0
	}
	return y
}

func fullDate(date string) string {
	if t, err := time.Parse("2006-01-02", strings.TrimSpace(date)); err == nil {
		return t.Format("2006-01-02")
	}
	return ""
}

func titleCase(s string) string {
	words := strings.Fields(s)
	for i, w := range words {
		r := []rune(w)
		r[0] = unicode.ToUpper(r[0])
		words[i] = string(r)
	}
	return strings.Join(words, " ")
}
