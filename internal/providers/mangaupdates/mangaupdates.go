// Package mangaupdates provides manga from MangaUpdates (no key needed).
package mangaupdates

import (
	"context"
	"math"
	"net/url"
	"regexp"
	"strconv"
	"strings"

	"github.com/rurutheGeek/ikki/internal/media"
	"github.com/rurutheGeek/ikki/internal/providers/common"
)

const endpoint = "https://api.mangaupdates.com/v1"

const pageSize = 20

type Provider struct{}

func New() *Provider { return &Provider{} }

func (p *Provider) Source() media.Source { return media.MangaUpdates }
func (p *Provider) Lots() []media.Lot    { return []media.Lot{media.Manga} }

type itemURL struct {
	Original string `json:"original"`
}

type itemImage struct {
	URL itemURL `json:"url"`
}

type itemGenre struct {
	Genre string `json:"genre"`
}

type itemCategory struct {
	Category string `json:"category"`
}

type itemBirthday struct {
	Day   int `json:"day"`
	Year  int `json:"year"`
	Month int `json:"month"`
}

type itemAuthor struct {
	Type       string        `json:"type"`
	Name       string        `json:"name"`
	Gender     string        `json:"gender"`
	AuthorID   int64         `json:"author_id"`
	Image      *itemImage    `json:"image"`
	Birthplace string        `json:"birthplace"`
	Birthday   *itemBirthday `json:"birthday"`
}

type itemPublisher struct {
	Name        string `json:"name"`
	Info        string `json:"info"`
	Site        string `json:"site"`
	PublisherID int64  `json:"publisher_id"`
}

type partialRecord struct {
	Title    string `json:"title"`
	SeriesID int64  `json:"series_id"`
}

type personSeries struct {
	SeriesList []partialRecord `json:"series_list"`
}

type metadataRecord struct {
	URL             string           `json:"url"`
	Year            string           `json:"year"`
	Title           string           `json:"title"`
	Type            string           `json:"type"`
	Status          string           `json:"status"`
	Associated      []partialRecord  `json:"associated"` // the other titles
	SeriesID        int64            `json:"series_id"`
	Image           *itemImage       `json:"image"`
	LatestChapter   int              `json:"latest_chapter"`
	Description     string           `json:"description"`
	Genres          []itemGenre      `json:"genres"`
	RelatedSeriesID int64            `json:"related_series_id"`
	BayesianRating  float64          `json:"bayesian_rating"`
	Authors         []itemAuthor     `json:"authors"`
	Categories      []itemCategory   `json:"categories"`
	Publishers      []itemPublisher  `json:"publishers"`
	RelatedSeries   []metadataRecord `json:"related_series"`
	Recommendations []metadataRecord `json:"recommendations"`
}

type searchResult struct {
	HitTitle string         `json:"hit_title"`
	Record   metadataRecord `json:"record"`
}

type searchResponse[T any] struct {
	TotalHits int `json:"total_hits"`
	Results   []T `json:"results"`
}

func imageURL(img *itemImage) string {
	if img == nil {
		return ""
	}
	return img.URL.Original
}

func parseYear(s string) int {
	y, err := strconv.Atoi(strings.TrimSpace(s))
	if err != nil {
		return 0
	}
	return y
}

func (p *Provider) Search(ctx context.Context, lot media.Lot, query string, page int) (media.SearchResults, error) {
	var out media.SearchResults
	if page < 1 {
		page = 1
	}
	body := map[string]any{"search": query, "perpage": pageSize, "page": page}
	var resp searchResponse[searchResult]
	if err := common.Do(ctx, "POST", endpoint+"/series/search", nil, body, &resp); err != nil {
		return out, err
	}
	for _, r := range resp.Results {
		if r.Record.SeriesID == 0 {
			continue
		}
		title := r.HitTitle
		if title == "" {
			title = r.Record.Title
		}
		out.Items = append(out.Items, media.SearchItem{
			Lot:         lot,
			Source:      media.MangaUpdates,
			Identifier:  strconv.FormatInt(r.Record.SeriesID, 10),
			Title:       title,
			Image:       imageURL(r.Record.Image),
			PublishYear: parseYear(r.Record.Year),
		})
	}
	out.Total = resp.TotalHits
	out.HasNext = page*pageSize < resp.TotalHits
	return out, nil
}

func (p *Provider) Details(ctx context.Context, lot media.Lot, identifier string) (media.Details, error) {
	var d media.Details
	var data metadataRecord
	if err := common.GetJSON(ctx, endpoint+"/series/"+url.PathEscape(identifier), nil, &data); err != nil {
		return d, err
	}
	volumes, chapters, status := extractStatus(data.Status)
	d = media.Details{
		Lot:              lot,
		Source:           media.MangaUpdates,
		Identifier:       identifier,
		Title:            data.Title,
		Description:      common.StripHTML(data.Description),
		PublishYear:      parseYear(data.Year),
		ProductionStatus: status,
		ProviderRating:   normalizeRating(data.BayesianRating),
		SourceURL:        data.URL,
	}
	if img := imageURL(data.Image); img != "" {
		d.Images = append(d.Images, img)
	}
	for _, g := range data.Genres {
		if g.Genre != "" {
			d.Genres = append(d.Genres, g.Genre)
		}
	}
	for _, c := range data.Categories {
		if c.Category != "" {
			d.Genres = append(d.Genres, c.Category)
		}
	}
	for _, a := range data.Authors {
		if a.AuthorID == 0 {
			continue
		}
		d.People = append(d.People, media.PersonRef{
			Source:     media.MangaUpdates,
			Identifier: strconv.FormatInt(a.AuthorID, 10),
			Name:       a.Name,
			Role:       a.Type,
		})
	}
	sp := &d.Specifics
	if volumes > 0 {
		sp.Volumes = volumes
	}
	if chapters == 0 {
		chapters = data.LatestChapter // of the translations
	}
	sp.Chapters = float64(chapters)
	var ids []int64
	for _, r := range data.Recommendations {
		if r.SeriesID != 0 {
			ids = append(ids, r.SeriesID)
		}
	}
	for _, r := range data.RelatedSeries {
		if r.RelatedSeriesID != 0 {
			ids = append(ids, r.RelatedSeriesID)
		}
	}
	for _, id := range ids {
		if ctx.Err() != nil {
			return d, ctx.Err()
		}
		var rel metadataRecord
		if err := common.GetJSON(ctx, endpoint+"/series/"+strconv.FormatInt(id, 10), nil, &rel); err != nil {
			continue
		}
		sid := rel.SeriesID
		if sid == 0 {
			sid = id
		}
		d.Suggestions = append(d.Suggestions, media.SearchItem{
			Lot:         media.Manga,
			Source:      media.MangaUpdates,
			Identifier:  strconv.FormatInt(sid, 10),
			Title:       rel.Title,
			Image:       imageURL(rel.Image),
			PublishYear: parseYear(rel.Year),
		})
	}
	return d, nil
}

// TellsNewWorks: MangaUpdates lists every manga of an author.
func (p *Provider) TellsNewWorks() bool { return true }

func (p *Provider) PersonDetails(ctx context.Context, identifier string) (media.PersonDetails, error) {
	var out media.PersonDetails
	var a itemAuthor
	if err := common.GetJSON(ctx, endpoint+"/authors/"+url.PathEscape(identifier), nil, &a); err != nil {
		return out, err
	}
	var related personSeries
	body := map[string]any{"orderby": "year"}
	if err := common.Do(ctx, "POST", endpoint+"/authors/"+url.PathEscape(identifier)+"/series", nil, body, &related); err != nil {
		return out, err
	}
	out = media.PersonDetails{
		Source:     media.MangaUpdates,
		Identifier: identifier,
		Name:       a.Name,
		Gender:     a.Gender,
		Undated:    true,
		Place:      a.Birthplace,
	}
	if a.Birthday != nil {
		out.BirthDate = common.Date(a.Birthday.Year, a.Birthday.Month, a.Birthday.Day)
	}
	if img := imageURL(a.Image); img != "" {
		out.Images = append(out.Images, img)
	}
	for _, r := range related.SeriesList {
		if r.SeriesID == 0 {
			continue
		}
		out.Works = append(out.Works, media.PersonWork{
			Item: media.SearchItem{
				Lot:        media.Manga,
				Source:     media.MangaUpdates,
				Identifier: strconv.FormatInt(r.SeriesID, 10),
				Title:      r.Title,
			},
			Role: "Author",
		})
	}
	return out, nil
}

var (
	volumesRe  = regexp.MustCompile(`(?i)(\d+)\+?\s*(?:[\w-]+\s+)?vol(?:ume)?s?\b`)
	chaptersRe = regexp.MustCompile(`(?i)(\d+)\+?\s*ch(?:apter|ap)?s?\b`)
	stateRe    = regexp.MustCompile(`\(([^()]*)\)`)
)

// extractStatus reads the free text MangaUpdates keeps about what is out, as in
// "14 Volumes | 85 Chapters (Ongoing)". The first line is about the work itself;
// others are about new editions.
func extractStatus(input string) (volumes, chapters int, status string) {
	first := ""
	for _, l := range strings.Split(common.StripHTML(input), "\n") {
		if first = strings.TrimSpace(l); first != "" {
			break
		}
	}
	if m := volumesRe.FindStringSubmatch(first); m != nil {
		volumes, _ = strconv.Atoi(m[1])
	}
	if m := chaptersRe.FindStringSubmatch(first); m != nil {
		chapters, _ = strconv.Atoi(m[1])
	}
	for _, m := range stateRe.FindAllStringSubmatch(first, -1) {
		if media.Status(m[1]) != "" {
			return volumes, chapters, m[1]
		}
	}
	return volumes, chapters, ""
}

// normalizeRating converts MangaUpdates' 0..10 bayesian rating to 0..100.
func normalizeRating(v float64) float64 {
	if v <= 0 {
		return 0
	}
	return math.Round(v*1000) / 100
}
