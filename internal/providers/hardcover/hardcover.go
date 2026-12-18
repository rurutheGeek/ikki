// Package hardcover provides books and book series from Hardcover.
// A Hardcover API token is required.
package hardcover

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"

	"github.com/rurutheGeek/ikki/internal/media"
	"github.com/rurutheGeek/ikki/internal/providers/common"
)

const (
	endpoint = "https://api.hardcover.app/v1/graphql"
	pageSize = 20
)

type Provider struct {
	apiKey string
}

func New(apiKey string) *Provider { return &Provider{apiKey: apiKey} }

func (p *Provider) Source() media.Source { return media.Hardcover }
func (p *Provider) Lots() []media.Lot    { return []media.Lot{media.Book} }

// flexString accepts a JSON string or number.
type flexString string

func (f *flexString) UnmarshalJSON(b []byte) error {
	s := strings.TrimSpace(string(b))
	if s == "" || s == "null" {
		*f = ""
		return nil
	}
	if s[0] == '"' {
		var str string
		if err := json.Unmarshal(b, &str); err != nil {
			return err
		}
		*f = flexString(str)
		return nil
	}
	*f = flexString(s)
	return nil
}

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

type gqlResponse struct {
	Data   json.RawMessage `json:"data"`
	Errors []struct {
		Message string `json:"message"`
	} `json:"errors"`
}

func (p *Provider) do(ctx context.Context, query string, out any) error {
	var resp gqlResponse
	headers := map[string]string{"Authorization": p.apiKey}
	if err := common.Do(ctx, "POST", endpoint, headers, map[string]any{"query": query}, &resp); err != nil {
		return err
	}
	if len(resp.Errors) > 0 {
		return fmt.Errorf("hardcover: %s", resp.Errors[0].Message)
	}
	if len(resp.Data) == 0 {
		return media.ErrNotFound
	}
	return json.Unmarshal(resp.Data, out)
}

type imageNode struct {
	URL string `json:"url"`
}

type searchDocument struct {
	ID          flexString `json:"id"`
	Title       string     `json:"title"`
	ReleaseYear int        `json:"release_year"`
	Image       *imageNode `json:"image"`
}

type searchData struct {
	Search struct {
		Results struct {
			Found int `json:"found"`
			Hits  []struct {
				Document searchDocument `json:"document"`
			} `json:"hits"`
		} `json:"results"`
	} `json:"search"`
}

func (p *Provider) Search(ctx context.Context, lot media.Lot, query string, page int) (media.SearchResults, error) {
	var out media.SearchResults
	if page < 1 {
		page = 1
	}
	q, _ := json.Marshal(query)
	gql := fmt.Sprintf(`query {
  search(page: %d, per_page: %d, query: %s, query_type: "book") {
    results
  }
}`, page, pageSize, string(q))
	var data searchData
	if err := p.do(ctx, gql, &data); err != nil {
		return out, err
	}
	res := data.Search.Results
	for _, h := range res.Hits {
		doc := h.Document
		item := media.SearchItem{
			Lot:         media.Book,
			Source:      media.Hardcover,
			Identifier:  string(doc.ID),
			Title:       doc.Title,
			PublishYear: doc.ReleaseYear,
		}
		if doc.Image != nil {
			item.Image = doc.Image.URL
		}
		out.Items = append(out.Items, item)
	}
	out.Total = res.Found
	out.HasNext = page*pageSize < res.Found
	return out, nil
}

type book struct {
	ID          flexString `json:"id"`
	Slug        string     `json:"slug"`
	Pages       int        `json:"pages"`
	Title       string     `json:"title"`
	Rating      flexFloat  `json:"rating"`
	Compilation bool       `json:"compilation"`
	Description string     `json:"description"`
	CachedTags  struct {
		Genre []struct {
			Tag string `json:"tag"`
		} `json:"Genre"`
	} `json:"cached_tags"`
	ReleaseDate *string     `json:"release_date"`
	ReleaseYear int         `json:"release_year"`
	Image       *imageNode  `json:"image"`
	Images      []imageNode `json:"images"`
	BookSeries  []struct {
		Series *struct {
			ID   flexString `json:"id"`
			Name string     `json:"name"`
		} `json:"series"`
	} `json:"book_series"`
	Contributions []struct {
		Contribution string      `json:"contribution"`
		AuthorID     *flexString `json:"author_id"`
		Author       *struct {
			Name string `json:"name"`
		} `json:"author"`
	} `json:"contributions"`
}

func (p *Provider) Details(ctx context.Context, lot media.Lot, identifier string) (media.Details, error) {
	var d media.Details
	id, err := strconv.Atoi(strings.TrimSpace(identifier))
	if err != nil {
		return d, media.ErrNotFound
	}
	gql := fmt.Sprintf(`query {
  books_by_pk(id: %d) {
    id
    slug
    pages
    title
    rating
    compilation
    description
    cached_tags
    release_date
    release_year
    image { url }
    images { url }
    book_series { series { id name } }
    contributions { contribution author_id author { name } }
  }
}`, id)
	var data struct {
		BooksByPK *book `json:"books_by_pk"`
	}
	if err := p.do(ctx, gql, &data); err != nil {
		return d, err
	}
	b := data.BooksByPK
	if b == nil {
		return d, media.ErrNotFound
	}
	d = media.Details{
		Lot:            media.Book,
		Source:         media.Hardcover,
		Identifier:     identifier,
		Title:          b.Title,
		Description:    common.StripHTML(b.Description),
		PublishYear:    b.ReleaseYear,
		ProviderRating: float64(b.Rating) * 20,
	}
	if b.ReleaseDate != nil {
		d.PublishDate = *b.ReleaseDate
		if d.PublishYear == 0 {
			d.PublishYear = common.Year(d.PublishDate)
		}
	}
	if b.Slug != "" {
		d.SourceURL = "https://hardcover.app/books/" + b.Slug
	}
	d.Specifics.Pages = b.Pages

	seen := map[string]bool{}
	addImage := func(s string) {
		if s != "" && !seen[s] {
			seen[s] = true
			d.Images = append(d.Images, s)
		}
	}
	if b.Image != nil {
		addImage(b.Image.URL)
	}
	for _, img := range b.Images {
		addImage(img.URL)
	}

	for _, g := range b.CachedTags.Genre {
		if g.Tag != "" && !seen["genre:"+g.Tag] {
			seen["genre:"+g.Tag] = true
			d.Genres = append(d.Genres, g.Tag)
		}
	}
	for _, s := range b.BookSeries {
		if s.Series == nil {
			continue
		}
		d.Groups = append(d.Groups, media.GroupRef{
			Source:     media.Hardcover,
			Identifier: string(s.Series.ID),
			Title:      s.Series.Name,
		})
	}
	for _, c := range b.Contributions {
		if c.AuthorID == nil || *c.AuthorID == "" || c.Author == nil {
			continue
		}
		role := c.Contribution
		if role == "" {
			role = "Author"
		}
		d.People = append(d.People, media.PersonRef{
			Source:     media.Hardcover,
			Identifier: "author:" + string(*c.AuthorID),
			Name:       c.Author.Name,
			Role:       role,
		})
	}
	return d, nil
}

func (p *Provider) GroupDetails(ctx context.Context, lot media.Lot, identifier string) (media.GroupDetails, error) {
	var out media.GroupDetails
	id, err := strconv.Atoi(strings.TrimSpace(identifier))
	if err != nil {
		return out, media.ErrNotFound
	}
	gql := fmt.Sprintf(`query {
  series_by_pk(id: %d) {
    id
    name
    slug
    books_count
    description
    book_series(
      order_by: { position: asc }
      where: {
        book: {
          book_status_id: { _eq: "1" }
          compilation: { _eq: false }
          default_physical_edition: { language_id: { _eq: 1 } }
        }
      }
    ) {
      book { id title }
    }
  }
}`, id)
	var data struct {
		SeriesByPK *struct {
			ID          flexString `json:"id"`
			Name        string     `json:"name"`
			Slug        string     `json:"slug"`
			BooksCount  int        `json:"books_count"`
			Description *string    `json:"description"`
			BookSeries  []struct {
				Book *struct {
					ID    flexString `json:"id"`
					Title string     `json:"title"`
				} `json:"book"`
			} `json:"book_series"`
		} `json:"series_by_pk"`
	}
	if err := p.do(ctx, gql, &data); err != nil {
		return out, err
	}
	s := data.SeriesByPK
	if s == nil {
		return out, media.ErrNotFound
	}
	out = media.GroupDetails{
		Lot:         media.Book,
		Source:      media.Hardcover,
		Identifier:  string(s.ID),
		Title:       s.Name,
		Description: common.StripHTML(derefString(s.Description)),
	}
	if s.Slug != "" {
		out.SourceURL = "https://hardcover.app/series/" + s.Slug
	}
	for _, bs := range s.BookSeries {
		if bs.Book == nil {
			continue
		}
		out.Items = append(out.Items, media.SearchItem{
			Lot:        media.Book,
			Source:     media.Hardcover,
			Identifier: string(bs.Book.ID),
			Title:      bs.Book.Title,
		})
	}
	return out, nil
}

func (p *Provider) PersonDetails(ctx context.Context, identifier string) (media.PersonDetails, error) {
	var out media.PersonDetails
	kind, idStr, ok := strings.Cut(identifier, ":")
	if !ok {
		kind, idStr = "author", identifier
	}
	if kind != "author" && kind != "publisher" {
		return out, media.ErrNotFound
	}
	id, err := strconv.Atoi(strings.TrimSpace(idStr))
	if err != nil {
		return out, media.ErrNotFound
	}
	if kind == "publisher" {
		return p.publisherDetails(ctx, identifier, id)
	}
	return p.authorDetails(ctx, identifier, id)
}

func (p *Provider) authorDetails(ctx context.Context, identifier string, id int) (media.PersonDetails, error) {
	var out media.PersonDetails
	gql := fmt.Sprintf(`query {
  authors_by_pk(id: %d) {
    id
    bio
    name
    slug
    links
    born_date
    death_date
    image { url }
    contributions { contribution book { id title } }
  }
}`, id)
	var data struct {
		AuthorsByPK *struct {
			ID            flexString      `json:"id"`
			Bio           *string         `json:"bio"`
			Name          string          `json:"name"`
			Slug          string          `json:"slug"`
			Links         json.RawMessage `json:"links"`
			BornDate      *string         `json:"born_date"`
			DeathDate     *string         `json:"death_date"`
			Image         *imageNode      `json:"image"`
			Contributions []struct {
				Contribution string `json:"contribution"`
				Book         *struct {
					ID    flexString `json:"id"`
					Title string     `json:"title"`
				} `json:"book"`
			} `json:"contributions"`
		} `json:"authors_by_pk"`
	}
	if err := p.do(ctx, gql, &data); err != nil {
		return out, err
	}
	a := data.AuthorsByPK
	if a == nil {
		return out, media.ErrNotFound
	}
	out = media.PersonDetails{
		Source:      media.Hardcover,
		Identifier:  identifier,
		Name:        a.Name,
		Description: common.StripHTML(derefString(a.Bio)),
	}
	if a.BornDate != nil {
		out.BirthDate = *a.BornDate
	}
	if a.DeathDate != nil {
		out.DeathDate = *a.DeathDate
	}
	if a.Image != nil && a.Image.URL != "" {
		out.Images = []string{a.Image.URL}
	}
	if a.Slug != "" {
		out.SourceURL = "https://hardcover.app/authors/" + a.Slug
	}
	for _, l := range parseLinks(a.Links) {
		if l != "" {
			out.Website = l
			break
		}
	}
	for _, c := range a.Contributions {
		if c.Book == nil {
			continue
		}
		role := c.Contribution
		if role == "" {
			role = "Author"
		}
		out.Works = append(out.Works, media.PersonWork{
			Item: media.SearchItem{
				Lot:        media.Book,
				Source:     media.Hardcover,
				Identifier: string(c.Book.ID),
				Title:      c.Book.Title,
			},
			Role: role,
		})
	}
	return out, nil
}

func (p *Provider) publisherDetails(ctx context.Context, identifier string, id int) (media.PersonDetails, error) {
	var out media.PersonDetails
	gql := fmt.Sprintf(`query {
  publishers_by_pk(id: %d) {
    id
    name
    slug
    editions(limit: 10000) { book { id title } }
  }
}`, id)
	var data struct {
		PublishersByPK *struct {
			ID       flexString `json:"id"`
			Name     string     `json:"name"`
			Slug     string     `json:"slug"`
			Editions []struct {
				Book *struct {
					ID    flexString `json:"id"`
					Title string     `json:"title"`
				} `json:"book"`
			} `json:"editions"`
		} `json:"publishers_by_pk"`
	}
	if err := p.do(ctx, gql, &data); err != nil {
		return out, err
	}
	pub := data.PublishersByPK
	if pub == nil {
		return out, media.ErrNotFound
	}
	out = media.PersonDetails{
		Source:     media.Hardcover,
		Identifier: identifier,
		Name:       pub.Name,
	}
	if pub.Slug != "" {
		out.SourceURL = "https://hardcover.app/publishers/" + pub.Slug
	}
	for _, e := range pub.Editions {
		if e.Book == nil {
			continue
		}
		out.Works = append(out.Works, media.PersonWork{
			Item: media.SearchItem{
				Lot:        media.Book,
				Source:     media.Hardcover,
				Identifier: string(e.Book.ID),
				Title:      e.Book.Title,
			},
			Role: "Publisher",
		})
	}
	return out, nil
}

func parseLinks(raw json.RawMessage) []string {
	if len(raw) == 0 {
		return nil
	}
	var objs []struct {
		URL string `json:"url"`
	}
	if err := json.Unmarshal(raw, &objs); err == nil && len(objs) > 0 {
		var out []string
		for _, o := range objs {
			if o.URL != "" {
				out = append(out, o.URL)
			}
		}
		return out
	}
	var strs []string
	if err := json.Unmarshal(raw, &strs); err == nil {
		return strs
	}
	return nil
}

func derefString(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}
