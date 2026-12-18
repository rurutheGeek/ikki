// Package audible provides audiobooks from Audible (no key needed).
package audible

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"unicode"

	"github.com/rurutheGeek/ikki/internal/media"
	"github.com/rurutheGeek/ikki/internal/providers/common"
)

const (
	audnexURL      = "https://api.audnex.us"
	pageSize       = 20
	responseGroups = "contributors,category_ladders,media,product_attrs,product_extended_attrs,series,relationships,rating"
)

// Provider talks to the Audible catalog API and the Audnex author API.
type Provider struct {
	baseURL string
}

// New returns an Audible provider for a locale (us, uk/gb, ca, au, in, jp, de, fr, es, it).
func New(locale string) *Provider {
	return &Provider{baseURL: "https://api.audible." + localeSuffix(locale) + "/1.0/catalog/products"}
}

func localeSuffix(locale string) string {
	switch strings.ToLower(strings.TrimSpace(locale)) {
	case "es":
		return "es"
	case "it":
		return "it"
	case "ca":
		return "ca"
	case "fr":
		return "fr"
	case "de":
		return "de"
	case "jp":
		return "co.jp"
	case "in":
		return "co.in"
	case "au":
		return "com.au"
	case "gb", "uk":
		return "co.uk"
	default:
		return "com"
	}
}

func (p *Provider) Source() media.Source { return media.Audible }
func (p *Provider) Lots() []media.Lot    { return []media.Lot{media.AudioBook} }

// flexFloat accepts a JSON number, numeric string, or null.
type flexFloat float64

func (f *flexFloat) UnmarshalJSON(b []byte) error {
	s := strings.TrimSpace(string(b))
	if s == "" || s == "null" {
		*f = 0
		return nil
	}
	if s[0] == '"' {
		var str string
		if err := json.Unmarshal(b, &str); err != nil {
			return err
		}
		s = str
	}
	v, err := strconv.ParseFloat(s, 64)
	if err != nil {
		*f = 0
		return nil
	}
	*f = flexFloat(v)
	return nil
}

type named struct {
	Name string `json:"name"`
}

type author struct {
	Name string `json:"name"`
	ASIN string `json:"asin"`
}

type seriesItem struct {
	ASIN  string `json:"asin"`
	Title string `json:"title"`
}

type poster struct {
	Image500  string `json:"500"`
	Image2400 string `json:"2400"`
}

type relationship struct {
	ASIN string `json:"asin"`
	Sort string `json:"sort"`
}

type categoryLadder struct {
	Ladder []named `json:"ladder"`
}

type rating struct {
	NumReviews          int `json:"num_reviews"`
	OverallDistribution struct {
		DisplayAverageRating flexFloat `json:"display_average_rating"`
	} `json:"overall_distribution"`
}

type product struct {
	ASIN                 string           `json:"asin"`
	Title                string           `json:"title"`
	ReleaseDate          string           `json:"release_date"`
	Rating               *rating          `json:"rating"`
	IsAdultProduct       bool             `json:"is_adult_product"`
	RuntimeLengthMin     int              `json:"runtime_length_min"`
	Series               []seriesItem     `json:"series"`
	PublisherSummary     string           `json:"publisher_summary"`
	MerchandisingSummary string           `json:"merchandising_summary"`
	Authors              []author         `json:"authors"`
	Narrators            []named          `json:"narrators"`
	ProductImages        *poster          `json:"product_images"`
	Relationships        []relationship   `json:"relationships"`
	CategoryLadders      []categoryLadder `json:"category_ladders"`
}

func (p product) image2400() string {
	if p.ProductImages == nil {
		return ""
	}
	return p.ProductImages.Image2400
}

func (p product) image500() string {
	if p.ProductImages == nil {
		return ""
	}
	return p.ProductImages.Image500
}

func (p product) summary() string {
	if p.PublisherSummary != "" {
		return p.PublisherSummary
	}
	return p.MerchandisingSummary
}

func (p *Provider) Search(ctx context.Context, lot media.Lot, query string, page int) (media.SearchResults, error) {
	var out media.SearchResults
	if page < 1 {
		page = 1
	}
	params := url.Values{
		"title":            {query},
		"page":             {strconv.Itoa(page - 1)},
		"num_results":      {strconv.Itoa(pageSize)},
		"products_sort_by": {"Relevance"},
		"image_sizes":      {"2400"},
		"response_groups":  {responseGroups},
	}
	var resp struct {
		TotalResults int       `json:"total_results"`
		Products     []product `json:"products"`
	}
	if err := common.GetJSON(ctx, p.baseURL+"?"+params.Encode(), nil, &resp); err != nil {
		return out, err
	}
	for _, item := range resp.Products {
		img := item.image2400()
		if img == "" {
			img = item.image500()
		}
		date := parseDate(item.ReleaseDate)
		out.Items = append(out.Items, media.SearchItem{
			Lot:         media.AudioBook,
			Source:      media.Audible,
			Identifier:  item.ASIN,
			Title:       item.Title,
			Image:       img,
			PublishYear: common.Year(date),
		})
	}
	out.Total = resp.TotalResults
	out.HasNext = page*pageSize < resp.TotalResults
	return out, nil
}

func (p *Provider) fetchProduct(ctx context.Context, id string) (product, error) {
	params := url.Values{
		"image_sizes":     {"2400"},
		"response_groups": {responseGroups},
	}
	var resp struct {
		Product product `json:"product"`
	}
	if err := common.GetJSON(ctx, p.baseURL+"/"+url.PathEscape(id)+"?"+params.Encode(), nil, &resp); err != nil {
		return product{}, err
	}
	if resp.Product.Title == "" {
		return product{}, media.ErrNotFound
	}
	return resp.Product, nil
}

func (p *Provider) Details(ctx context.Context, lot media.Lot, identifier string) (media.Details, error) {
	var d media.Details
	id := strings.TrimSpace(identifier)
	if id == "" {
		return d, media.ErrNotFound
	}
	item, err := p.fetchProduct(ctx, id)
	if err != nil {
		return d, err
	}
	d = toDetails(id, item)
	for _, s := range item.Series {
		if s.ASIN == "" {
			continue
		}
		d.Groups = append(d.Groups, media.GroupRef{
			Source:     media.Audible,
			Identifier: s.ASIN,
			Title:      s.Title,
		})
	}
	for _, simType := range []string{"InTheSameSeries", "RawSimilarities", "ByTheSameAuthor", "NextInSameSeries", "ByTheSameNarrator"} {
		params := url.Values{
			"response_groups": {"media"},
			"similarity_type": {simType},
		}
		var resp struct {
			SimilarProducts []product `json:"similar_products"`
		}
		if err := common.GetJSON(ctx, p.baseURL+"/"+url.PathEscape(id)+"/sims?"+params.Encode(), nil, &resp); err != nil {
			return d, err
		}
		for _, sim := range resp.SimilarProducts {
			if sim.ASIN == "" || hasSuggestion(d.Suggestions, sim.ASIN) {
				continue
			}
			d.Suggestions = append(d.Suggestions, media.SearchItem{
				Lot:        media.AudioBook,
				Source:     media.Audible,
				Identifier: sim.ASIN,
				Title:      sim.Title,
				Image:      sim.image500(),
			})
		}
	}
	return d, nil
}

func hasSuggestion(items []media.SearchItem, id string) bool {
	for _, s := range items {
		if s.Identifier == id {
			return true
		}
	}
	return false
}

func toDetails(identifier string, item product) media.Details {
	date := parseDate(item.ReleaseDate)
	d := media.Details{
		Lot:         media.AudioBook,
		Source:      media.Audible,
		Identifier:  identifier,
		Title:       item.Title,
		Description: common.StripHTML(item.summary()),
		PublishYear: common.Year(date),
		PublishDate: date,
		IsNSFW:      item.IsAdultProduct,
		SourceURL:   fmt.Sprintf("https://www.audible.com/pd/%s/%s", url.PathEscape(item.Title), url.PathEscape(item.ASIN)),
		Genres:      genresFrom(item.CategoryLadders),
		Specifics:   media.Specifics{Runtime: item.RuntimeLengthMin},
	}
	if item.ASIN != "" {
		d.ExternalIDs = map[string]string{"asin": item.ASIN}
	}
	seen := map[string]bool{}
	for _, img := range []string{item.image2400(), item.image500()} {
		if img != "" && !seen[img] {
			seen[img] = true
			d.Images = append(d.Images, img)
		}
	}
	for _, a := range item.Authors {
		if a.ASIN == "" {
			continue
		}
		d.People = append(d.People, media.PersonRef{
			Source:     media.Audible,
			Identifier: a.ASIN,
			Name:       a.Name,
			Role:       "Author",
		})
	}
	for _, n := range item.Narrators {
		if n.Name == "" {
			continue
		}
		d.FreeCreators = append(d.FreeCreators, media.FreeCreator{Name: n.Name, Role: "Narrator"})
	}
	if item.Rating != nil && item.Rating.NumReviews > 0 {
		// Audible reports a 0..5 star average.
		d.ProviderRating = math.Round(float64(item.Rating.OverallDistribution.DisplayAverageRating)*20*100) / 100
	}
	return d
}

func genresFrom(ladders []categoryLadder) []string {
	seen := map[string]bool{}
	var out []string
	for _, cl := range ladders {
		for _, l := range cl.Ladder {
			for _, part := range strings.Split(l.Name, " & ") {
				g := titleCase(part)
				if g != "" && !seen[g] {
					seen[g] = true
					out = append(out, g)
				}
			}
		}
	}
	return out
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

func parseDate(s string) string {
	s = strings.TrimSpace(s)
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

func (p *Provider) GroupDetails(ctx context.Context, lot media.Lot, identifier string) (media.GroupDetails, error) {
	var out media.GroupDetails
	id := strings.TrimSpace(identifier)
	if id == "" {
		return out, media.ErrNotFound
	}
	item, err := p.fetchProduct(ctx, id)
	if err != nil {
		return out, err
	}
	out = media.GroupDetails{
		Lot:         media.AudioBook,
		Source:      media.Audible,
		Identifier:  id,
		Title:       item.Title,
		Description: common.StripHTML(item.summary()),
		SourceURL:   fmt.Sprintf("https://www.audible.com/series/%s/%s", url.PathEscape(id), url.PathEscape(item.Title)),
	}
	seen := map[string]bool{}
	for _, img := range []string{item.image2400(), item.image500()} {
		if img != "" && !seen[img] {
			seen[img] = true
			out.Images = append(out.Images, img)
		}
	}
	rels := append([]relationship(nil), item.Relationships...)
	sort.SliceStable(rels, func(i, j int) bool {
		return parseSort(rels[i].Sort) < parseSort(rels[j].Sort)
	})
	for _, r := range rels {
		if r.ASIN == "" {
			continue
		}
		child, err := p.fetchProduct(ctx, r.ASIN)
		if err != nil {
			return out, err
		}
		img := child.image2400()
		if img == "" {
			img = child.image500()
		}
		out.Items = append(out.Items, media.SearchItem{
			Lot:         media.AudioBook,
			Source:      media.Audible,
			Identifier:  r.ASIN,
			Title:       child.Title,
			Image:       img,
			PublishYear: common.Year(parseDate(child.ReleaseDate)),
		})
	}
	return out, nil
}

func parseSort(s string) int {
	n, err := strconv.Atoi(strings.TrimSpace(s))
	if err != nil {
		return 0
	}
	return n
}

func (p *Provider) PersonDetails(ctx context.Context, identifier string) (media.PersonDetails, error) {
	var out media.PersonDetails
	id := strings.TrimPrefix(strings.TrimSpace(identifier), "author:")
	if id == "" {
		return out, media.ErrNotFound
	}
	var resp struct {
		ASIN        string `json:"asin"`
		Name        string `json:"name"`
		Description string `json:"description"`
		Image       string `json:"image"`
	}
	params := url.Values{"region": {"us"}}
	if err := common.GetJSON(ctx, audnexURL+"/authors/"+url.PathEscape(id)+"?"+params.Encode(), nil, &resp); err != nil {
		return out, err
	}
	if resp.Name == "" && resp.ASIN == "" {
		return out, media.ErrNotFound
	}
	out = media.PersonDetails{
		Source:      media.Audible,
		Identifier:  identifier,
		Name:        resp.Name,
		Description: common.StripHTML(resp.Description),
		SourceURL:   fmt.Sprintf("https://www.audible.com/author/%s/%s", url.PathEscape(resp.Name), url.PathEscape(id)),
	}
	if resp.Image != "" {
		out.Images = []string{resp.Image}
	}
	return out, nil
}
