// Package openlibrary provides books from Open Library (no key needed).
package openlibrary

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/rurutheGeek/ikki/internal/media"
	"github.com/rurutheGeek/ikki/internal/providers/common"
)

const (
	apiURL   = "https://openlibrary.org"
	imageURL = "https://covers.openlibrary.org"
	pageSize = 20
	// coverSize is the largest Open Library cover size.
	coverSize = "L"
)

type Provider struct{}

func New() *Provider { return &Provider{} }

func (p *Provider) Source() media.Source { return media.OpenLibrary }
func (p *Provider) Lots() []media.Lot    { return []media.Lot{media.Book} }

func bookImage(c int64) string {
	return fmt.Sprintf("%s/b/id/%d-%s.jpg?default=false", imageURL, c, coverSize)
}

func authorImage(c int64) string {
	return fmt.Sprintf("%s/a/id/%d-%s.jpg?default=false", imageURL, c, coverSize)
}

func getKey(key string) string {
	key = strings.TrimRight(key, "/")
	if i := strings.LastIndex(key, "/"); i >= 0 {
		return key[i+1:]
	}
	return key
}

type searchResponse struct {
	NumFound int `json:"numFound"`
	Docs     []struct {
		Key              string `json:"key"`
		Title            string `json:"title"`
		AuthorName       []string
		CoverI           int64 `json:"cover_i"`
		FirstPublishYear int   `json:"first_publish_year"`
	} `json:"docs"`
}

func (p *Provider) Search(ctx context.Context, lot media.Lot, query string, page int) (media.SearchResults, error) {
	var out media.SearchResults
	if page < 1 {
		page = 1
	}
	params := url.Values{
		"q":      {query},
		"type":   {"work"},
		"fields": {"key,title,author_name,cover_i,first_publish_year"},
		"limit":  {strconv.Itoa(pageSize)},
		"offset": {strconv.Itoa((page - 1) * pageSize)},
	}
	var resp searchResponse
	if err := common.GetJSON(ctx, apiURL+"/search.json?"+params.Encode(), nil, &resp); err != nil {
		return out, err
	}
	for _, d := range resp.Docs {
		item := media.SearchItem{
			Lot:         media.Book,
			Source:      media.OpenLibrary,
			Identifier:  getKey(d.Key),
			Title:       d.Title,
			PublishYear: d.FirstPublishYear,
		}
		if d.CoverI > 0 {
			item.Image = bookImage(d.CoverI)
		}
		out.Items = append(out.Items, item)
	}
	out.Total = resp.NumFound
	out.HasNext = page*pageSize < resp.NumFound
	return out, nil
}

type workResponse struct {
	Key         string            `json:"key"`
	Title       string            `json:"title"`
	Covers      []int64           `json:"covers"`
	Subjects    []string          `json:"subjects"`
	Description json.RawMessage   `json:"description"`
	Authors     []json.RawMessage `json:"authors"`
}

type editionsResponse struct {
	Entries []struct {
		Key           string  `json:"key"`
		Title         string  `json:"title"`
		Covers        []int64 `json:"covers"`
		PublishDate   string  `json:"publish_date"`
		NumberOfPages int     `json:"number_of_pages"`
	} `json:"entries"`
}

func parseDescription(raw json.RawMessage) string {
	if len(raw) == 0 {
		return ""
	}
	var s string
	if err := json.Unmarshal(raw, &s); err == nil {
		return s
	}
	var obj struct {
		Value string `json:"value"`
	}
	if err := json.Unmarshal(raw, &obj); err == nil {
		return obj.Value
	}
	return ""
}

func parseType(raw json.RawMessage) string {
	if len(raw) == 0 {
		return ""
	}
	var s string
	if err := json.Unmarshal(raw, &s); err == nil {
		return s
	}
	var obj struct {
		Key string `json:"key"`
	}
	if err := json.Unmarshal(raw, &obj); err == nil {
		return obj.Key
	}
	return ""
}

func parseAuthor(raw json.RawMessage) (id, role string) {
	var nested struct {
		Author struct {
			Key string `json:"key"`
		} `json:"author"`
		Type json.RawMessage `json:"type"`
	}
	if err := json.Unmarshal(raw, &nested); err == nil && nested.Author.Key != "" {
		r := parseType(nested.Type)
		if r == "" || strings.Contains(r, "author_role") {
			r = "Author"
		} else {
			r = titleCase(strings.TrimPrefix(r, "/type/"))
		}
		return getKey(nested.Author.Key), r
	}
	var flat struct {
		Key string `json:"key"`
	}
	if err := json.Unmarshal(raw, &flat); err == nil && flat.Key != "" {
		return getKey(flat.Key), "Author"
	}
	return "", ""
}

var dateLayouts = []string{
	"Jan 2, 2006",
	"January 2, 2006",
	"2 Jan 2006",
	"_2 January 2006",
	"_2 Jan 2006",
	"2006-01-02",
}

func parseFullDate(s string) (time.Time, bool) {
	s = strings.TrimSpace(s)
	for _, layout := range dateLayouts {
		if t, err := time.Parse(layout, s); err == nil {
			return t, true
		}
	}
	return time.Time{}, false
}

func parseYear(s string) int {
	s = strings.TrimSpace(s)
	if len(s) < 4 {
		return 0
	}
	y, err := strconv.Atoi(s[:4])
	if err != nil || y <= 0 {
		return 0
	}
	return y
}

func (p *Provider) Details(ctx context.Context, lot media.Lot, identifier string) (media.Details, error) {
	var d media.Details
	id := getKey(identifier)
	var work workResponse
	if err := common.GetJSON(ctx, apiURL+"/works/"+url.PathEscape(id)+".json", nil, &work); err != nil {
		return d, err
	}
	var editions editionsResponse
	if err := common.GetJSON(ctx, apiURL+"/works/"+url.PathEscape(id)+"/editions.json", nil, &editions); err != nil {
		return d, err
	}

	d = media.Details{
		Lot:         media.Book,
		Source:      media.OpenLibrary,
		Identifier:  id,
		Title:       work.Title,
		Description: common.StripHTML(parseDescription(work.Description)),
		SourceURL:   apiURL + "/works/" + id,
	}

	var images []string
	seen := map[string]bool{}
	addImage := func(s string) {
		if s != "" && !seen[s] {
			seen[s] = true
			images = append(images, s)
		}
	}
	for _, c := range work.Covers {
		if c > 0 {
			addImage(bookImage(c))
		}
	}

	var pages int
	var firstDate time.Time
	var firstYear int
	for _, e := range editions.Entries {
		if e.NumberOfPages > pages {
			pages = e.NumberOfPages
		}
		for _, c := range e.Covers {
			if c > 0 {
				addImage(bookImage(c))
			}
		}
		if t, ok := parseFullDate(e.PublishDate); ok {
			if firstDate.IsZero() || t.Before(firstDate) {
				firstDate = t
			}
		} else if y := parseYear(e.PublishDate); y > 0 {
			if firstYear == 0 || y < firstYear {
				firstYear = y
			}
		}
	}
	d.Images = images
	d.Specifics.Pages = pages
	if !firstDate.IsZero() {
		d.PublishDate = firstDate.Format("2006-01-02")
		d.PublishYear = firstDate.Year()
	} else if firstYear > 0 {
		d.PublishYear = firstYear
	}

	for _, raw := range work.Authors {
		aid, role := parseAuthor(raw)
		if aid == "" {
			continue
		}
		d.People = append(d.People, media.PersonRef{
			Source:     media.OpenLibrary,
			Identifier: aid,
			Role:       role,
		})
	}

	for _, s := range work.Subjects {
		for _, part := range strings.Split(s, ", ") {
			part = strings.TrimSpace(part)
			if part != "" && !machineTag.MatchString(part) {
				d.Genres = append(d.Genres, titleCase(part))
			}
		}
	}
	return d, nil
}

// machineTag is a note for programs among the subjects, such as
// "award:hugo_award=1966" or "nyt:mass_market_monthly=2021-11-07".
var machineTag = regexp.MustCompile(`^[a-z_]+:\S`)

type authorResponse struct {
	Key       string          `json:"key"`
	Name      string          `json:"name"`
	Bio       json.RawMessage `json:"bio"`
	Photos    []int64         `json:"photos"`
	BirthDate string          `json:"birth_date"`
	DeathDate string          `json:"death_date"`
	Links     []struct {
		URL string `json:"url"`
	} `json:"links"`
}

func (p *Provider) PersonDetails(ctx context.Context, identifier string) (media.PersonDetails, error) {
	var out media.PersonDetails
	id := getKey(identifier)
	var a authorResponse
	if err := common.GetJSON(ctx, apiURL+"/authors/"+url.PathEscape(id)+".json", nil, &a); err != nil {
		return out, err
	}
	out.Source = media.OpenLibrary
	out.Identifier = id
	out.Name = a.Name
	out.Description = common.StripHTML(parseDescription(a.Bio))
	if t, ok := parseFullDate(a.BirthDate); ok {
		out.BirthDate = t.Format("2006-01-02")
	}
	if t, ok := parseFullDate(a.DeathDate); ok {
		out.DeathDate = t.Format("2006-01-02")
	}
	seen := map[string]bool{}
	for _, c := range a.Photos {
		if c <= 0 {
			continue
		}
		img := authorImage(c)
		if !seen[img] {
			seen[img] = true
			out.Images = append(out.Images, img)
		}
	}
	out.SourceURL = apiURL + "/authors/" + id
	for _, l := range a.Links {
		if l.URL != "" {
			out.Website = l.URL
			out.SourceURL = l.URL
			break
		}
	}
	return out, nil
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
