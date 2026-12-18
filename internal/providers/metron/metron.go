// Package metron provides comic books from Metron. It needs a username and
// password sent with HTTP basic auth.
package metron

import (
	"context"
	"encoding/base64"
	"net/url"
	"strconv"
	"strings"

	"github.com/rurutheGeek/ikki/internal/media"
	"github.com/rurutheGeek/ikki/internal/providers/common"
)

const (
	apiURL   = "https://metron.cloud/api"
	webURL   = "https://metron.cloud"
	pageSize = 20
)

type Provider struct {
	username string
	password string
}

func New(username, password string) *Provider {
	return &Provider{username: username, password: password}
}

func (p *Provider) Source() media.Source { return media.Metron }
func (p *Provider) Lots() []media.Lot    { return []media.Lot{media.ComicBook} }

func (p *Provider) headers() map[string]string {
	creds := base64.StdEncoding.EncodeToString([]byte(p.username + ":" + p.password))
	return map[string]string{"Authorization": "Basic " + creds}
}

func (p *Provider) get(ctx context.Context, path string, params url.Values, out any) error {
	u := apiURL + path
	if len(params) > 0 {
		u += "?" + params.Encode()
	}
	return common.GetJSON(ctx, u, p.headers(), out)
}

type paginated[T any] struct {
	Count   int `json:"count"`
	Results []T `json:"results"`
}

type issueListSeries struct {
	Name string `json:"name"`
}

type issueListItem struct {
	ID        int64           `json:"id"`
	Image     string          `json:"image"`
	Number    string          `json:"number"`
	Series    issueListSeries `json:"series"`
	CoverDate string          `json:"cover_date"`
}

type issueCreditRole struct {
	Name string `json:"name"`
}

type issueCredit struct {
	ID      int64             `json:"id"`
	Creator string            `json:"creator"`
	Role    []issueCreditRole `json:"role"`
}

type issueCharacter struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
}

type issueArc struct {
	ID int64 `json:"id"`
}

type issueDetailSeries struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
}

type issueDetail struct {
	ID         int64             `json:"id"`
	Desc       string            `json:"desc"`
	Image      string            `json:"image"`
	Number     string            `json:"number"`
	PageCount  int               `json:"page_count"`
	Series     issueDetailSeries `json:"series"`
	CoverDate  string            `json:"cover_date"`
	Arcs       []issueArc        `json:"arcs"`
	Credits    []issueCredit     `json:"credits"`
	Characters []issueCharacter  `json:"characters"`
}

type seriesListItem struct {
	ID         int64  `json:"id"`
	Name       string `json:"name"`
	IssueCount int    `json:"issue_count"`
}

type seriesDetail struct {
	ID         int64  `json:"id"`
	Name       string `json:"name"`
	Desc       string `json:"desc"`
	IssueCount int    `json:"issue_count"`
}

type creatorDetail struct {
	Name  string `json:"name"`
	Desc  string `json:"desc"`
	Birth string `json:"birth"`
	Death string `json:"death"`
	Image string `json:"image"`
}

func issueTitle(seriesName, number string) string {
	number = strings.TrimSpace(number)
	if number == "" {
		return seriesName
	}
	return seriesName + " #" + number
}

func parseDate(s string) string {
	s = strings.TrimSpace(s)
	if len(s) < 10 {
		return ""
	}
	// Metron dates are usually full YYYY-MM-DD strings.
	y, err1 := strconv.Atoi(s[:4])
	m, err2 := strconv.Atoi(s[5:7])
	d, err3 := strconv.Atoi(s[8:10])
	if err1 != nil || err2 != nil || err3 != nil || s[4] != '-' || s[7] != '-' {
		return ""
	}
	return common.Date(y, m, d)
}

func (p *Provider) Search(ctx context.Context, lot media.Lot, query string, page int) (media.SearchResults, error) {
	var out media.SearchResults
	if page < 1 {
		page = 1
	}
	params := url.Values{
		"page":        {strconv.Itoa(page)},
		"series_name": {query},
		"page_size":   {strconv.Itoa(pageSize)},
	}
	var resp paginated[issueListItem]
	if err := p.get(ctx, "/issue/", params, &resp); err != nil {
		return out, err
	}
	for _, issue := range resp.Results {
		date := parseDate(issue.CoverDate)
		out.Items = append(out.Items, media.SearchItem{
			Lot:         lot,
			Source:      media.Metron,
			Identifier:  strconv.FormatInt(issue.ID, 10),
			Title:       issueTitle(issue.Series.Name, issue.Number),
			Image:       issue.Image,
			PublishYear: common.Year(date),
		})
	}
	out.Total = resp.Count
	out.HasNext = page*pageSize < resp.Count
	return out, nil
}

func (p *Provider) Details(ctx context.Context, lot media.Lot, identifier string) (media.Details, error) {
	var d media.Details
	id := strings.TrimSpace(identifier)
	if id == "" {
		return d, media.ErrNotFound
	}
	var issue issueDetail
	if err := p.get(ctx, "/issue/"+url.PathEscape(id)+"/", nil, &issue); err != nil {
		return d, err
	}
	if issue.ID == 0 && issue.Series.Name == "" {
		return d, media.ErrNotFound
	}
	date := parseDate(issue.CoverDate)
	d = media.Details{
		Lot:         lot,
		Source:      media.Metron,
		Identifier:  id,
		Title:       issueTitle(issue.Series.Name, issue.Number),
		Description: common.StripHTML(issue.Desc),
		PublishYear: common.Year(date),
		PublishDate: date,
		SourceURL:   webURL + "/issue/" + url.PathEscape(id),
		Specifics:   media.Specifics{Pages: issue.PageCount},
	}
	if issue.Image != "" {
		d.Images = append(d.Images, issue.Image)
	}
	for _, credit := range issue.Credits {
		if credit.Creator == "" {
			continue
		}
		roles := make([]string, 0, len(credit.Role))
		for _, r := range credit.Role {
			if r.Name != "" {
				roles = append(roles, r.Name)
			}
		}
		if credit.ID > 0 {
			d.People = append(d.People, media.PersonRef{
				Source:     media.Metron,
				Identifier: strconv.FormatInt(credit.ID, 10),
				Name:       credit.Creator,
				Role:       strings.Join(roles, ", "),
			})
		} else {
			d.FreeCreators = append(d.FreeCreators, media.FreeCreator{Name: credit.Creator, Role: strings.Join(roles, ", ")})
		}
	}
	for _, character := range issue.Characters {
		if character.Name == "" {
			continue
		}
		d.FreeCreators = append(d.FreeCreators, media.FreeCreator{Name: character.Name, Role: "Character"})
	}
	if issue.Series.ID > 0 || issue.Series.Name != "" {
		d.Groups = append(d.Groups, media.GroupRef{
			Source:     media.Metron,
			Identifier: strconv.FormatInt(issue.Series.ID, 10),
			Title:      issue.Series.Name,
		})
	}
	seen := map[string]bool{}
	for i, arc := range issue.Arcs {
		if i >= 3 {
			break
		}
		params := url.Values{"page_size": {strconv.Itoa(pageSize)}}
		var arcs paginated[issueListItem]
		if err := p.get(ctx, "/arc/"+strconv.FormatInt(arc.ID, 10)+"/issue_list/", params, &arcs); err != nil {
			return d, err
		}
		for _, item := range arcs.Results {
			if item.ID == issue.ID {
				continue
			}
			itemID := strconv.FormatInt(item.ID, 10)
			if seen[itemID] {
				continue
			}
			seen[itemID] = true
			itemDate := parseDate(item.CoverDate)
			d.Suggestions = append(d.Suggestions, media.SearchItem{
				Lot:         media.ComicBook,
				Source:      media.Metron,
				Identifier:  itemID,
				Title:       issueTitle(item.Series.Name, item.Number),
				Image:       item.Image,
				PublishYear: common.Year(itemDate),
			})
		}
	}
	return d, nil
}

func (p *Provider) GroupDetails(ctx context.Context, lot media.Lot, identifier string) (media.GroupDetails, error) {
	var out media.GroupDetails
	id := strings.TrimSpace(identifier)
	if id == "" {
		return out, media.ErrNotFound
	}
	var series seriesDetail
	if err := p.get(ctx, "/series/"+url.PathEscape(id)+"/", nil, &series); err != nil {
		return out, err
	}
	if series.ID == 0 && series.Name == "" {
		return out, media.ErrNotFound
	}
	out = media.GroupDetails{
		Lot:         media.ComicBook,
		Source:      media.Metron,
		Identifier:  strconv.FormatInt(series.ID, 10),
		Title:       series.Name,
		Description: common.StripHTML(series.Desc),
		SourceURL:   webURL + "/series/" + url.PathEscape(id),
	}
	const seriesPageSize = 100
	for page := 1; ; page++ {
		params := url.Values{
			"page":      {strconv.Itoa(page)},
			"page_size": {strconv.Itoa(seriesPageSize)},
		}
		var issues paginated[issueListItem]
		if err := p.get(ctx, "/series/"+url.PathEscape(id)+"/issue_list/", params, &issues); err != nil {
			return out, err
		}
		for _, issue := range issues.Results {
			date := parseDate(issue.CoverDate)
			seriesName := issue.Series.Name
			if seriesName == "" {
				seriesName = series.Name
			}
			out.Items = append(out.Items, media.SearchItem{
				Lot:         media.ComicBook,
				Source:      media.Metron,
				Identifier:  strconv.FormatInt(issue.ID, 10),
				Title:       issueTitle(seriesName, issue.Number),
				Image:       issue.Image,
				PublishYear: common.Year(date),
			})
		}
		if len(issues.Results) == 0 || page*seriesPageSize >= issues.Count {
			break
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
	var creator creatorDetail
	if err := p.get(ctx, "/creator/"+url.PathEscape(id)+"/", nil, &creator); err != nil {
		return out, err
	}
	if creator.Name == "" && creator.Desc == "" && creator.Birth == "" && creator.Death == "" && creator.Image == "" {
		return out, media.ErrNotFound
	}
	name := creator.Name
	if name == "" {
		name = "Unknown"
	}
	out = media.PersonDetails{
		Source:      media.Metron,
		Identifier:  id,
		Name:        name,
		Description: common.StripHTML(creator.Desc),
		BirthDate:   parseDate(creator.Birth),
		DeathDate:   parseDate(creator.Death),
		SourceURL:   webURL + "/creator/" + url.PathEscape(id),
	}
	if creator.Image != "" {
		out.Images = append(out.Images, creator.Image)
	}
	return out, nil
}
