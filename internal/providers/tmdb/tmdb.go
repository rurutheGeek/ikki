// Package tmdb provides movies and shows from The Movie Database (TMDB).
package tmdb

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"sort"
	"strconv"
	"strings"

	"github.com/rurutheGeek/ikki/internal/media"
	"github.com/rurutheGeek/ikki/internal/providers/common"
)

const (
	imageBase  = "https://image.tmdb.org/t/p/original"
	pageSize   = 20
	maxPageCnt = 5
)

// apiBase is a variable so tests can point it at a fake server.
var apiBase = "https://api.themoviedb.org/3"

type Provider struct {
	AccessToken string
	Locale      string
}

func New(accessToken, locale string) *Provider {
	if locale == "" {
		locale = "en-US"
	}
	return &Provider{AccessToken: accessToken, Locale: locale}
}

func (p *Provider) Source() media.Source { return media.TMDB }
func (p *Provider) Lots() []media.Lot    { return []media.Lot{media.Movie, media.Show} }

func (p *Provider) image(path string) string {
	if path == "" {
		return ""
	}
	return imageBase + path
}

func (p *Provider) get(ctx context.Context, path string, params url.Values, out any) error {
	u := apiBase + path
	if len(params) > 0 {
		u += "?" + params.Encode()
	}
	return common.GetJSON(ctx, u, map[string]string{"Authorization": "Bearer " + p.AccessToken}, out)
}

func (p *Provider) langParams() url.Values {
	v := url.Values{}
	if p.Locale != "" {
		v.Set("language", p.Locale)
	}
	return v
}

type flexString string

func (f *flexString) UnmarshalJSON(b []byte) error {
	s := strings.TrimSpace(string(b))
	if s == "null" {
		*f = ""
		return nil
	}
	if strings.HasPrefix(s, `"`) {
		var v string
		if err := json.Unmarshal(b, &v); err != nil {
			return err
		}
		*f = flexString(v)
		return nil
	}
	*f = flexString(strings.Trim(s, `"`))
	return nil
}

type tmdbEntry struct {
	ID          int    `json:"id"`
	Title       string `json:"title"`
	Name        string `json:"name"`
	PosterPath  string `json:"poster_path"`
	ReleaseDate string `json:"release_date"`
	FirstAir    string `json:"first_air_date"`
}

func (e tmdbEntry) title() string {
	if e.Title != "" {
		return e.Title
	}
	return e.Name
}

func (e tmdbEntry) date() string {
	if e.ReleaseDate != "" {
		return e.ReleaseDate
	}
	return e.FirstAir
}

type tmdbList struct {
	Page         int         `json:"page"`
	TotalPages   int         `json:"total_pages"`
	TotalResults int         `json:"total_results"`
	Results      []tmdbEntry `json:"results"`
}

func (p *Provider) Search(ctx context.Context, lot media.Lot, query string, page int) (media.SearchResults, error) {
	var out media.SearchResults
	if page < 1 {
		page = 1
	}
	var path string
	switch lot {
	case media.Movie:
		path = "/search/movie"
	case media.Show:
		path = "/search/tv"
	default:
		return out, fmt.Errorf("tmdb: unsupported lot %s", lot)
	}
	params := p.langParams()
	params.Set("query", query)
	params.Set("page", strconv.Itoa(page))
	params.Set("include_adult", "true")
	var r tmdbList
	if err := p.get(ctx, path, params, &r); err != nil {
		return out, err
	}
	for _, e := range r.Results {
		out.Items = append(out.Items, media.SearchItem{
			Lot:         lot,
			Source:      media.TMDB,
			Identifier:  strconv.Itoa(e.ID),
			Title:       e.title(),
			Image:       p.image(e.PosterPath),
			PublishYear: common.Year(e.date()),
		})
	}
	out.Total = r.TotalResults
	if r.TotalPages > 0 {
		out.HasNext = page < r.TotalPages
	} else {
		out.HasNext = len(r.Results) >= pageSize
	}
	return out, nil
}

type named struct {
	Name string `json:"name"`
}

type collectionRef struct {
	ID         int    `json:"id"`
	Name       string `json:"name"`
	PosterPath string `json:"poster_path"`
}

type companyRef struct {
	ID   int    `json:"id"`
	Name string `json:"name"`
}

type credit struct {
	ID                 int    `json:"id"`
	Name               string `json:"name"`
	Character          string `json:"character"`
	Job                string `json:"job"`
	KnownForDepartment string `json:"known_for_department"`
	ProfilePath        string `json:"profile_path"`
	MediaType          string `json:"media_type"`
	Title              string `json:"title"`
	PosterPath         string `json:"poster_path"`
	ReleaseDate        string `json:"release_date"`
	FirstAir           string `json:"first_air_date"`
}

type creditsResponse struct {
	Cast []credit `json:"cast"`
	Crew []credit `json:"crew"`
}

type imageEntry struct {
	FilePath string `json:"file_path"`
}

type imagesResponse struct {
	Posters   []imageEntry `json:"posters"`
	Backdrops []imageEntry `json:"backdrops"`
	Logos     []imageEntry `json:"logos"`
	Profiles  []imageEntry `json:"profiles"`
}

type externalIDs struct {
	IMDbID     string     `json:"imdb_id"`
	TVDBID     flexString `json:"tvdb_id"`
	TVRageID   flexString `json:"tvrage_id"`
	WikidataID string     `json:"wikidata_id"`
	FacebookID string     `json:"facebook_id"`
	Instagram  string     `json:"instagram_id"`
	TwitterID  string     `json:"twitter_id"`
}

func (e externalIDs) values() map[string]string {
	m := map[string]string{}
	add := func(k, v string) {
		if v != "" {
			m[k] = v
		}
	}
	add("imdb", e.IMDbID)
	add("tvdb", string(e.TVDBID))
	add("tvrage", string(e.TVRageID))
	add("wikidata", e.WikidataID)
	add("facebook", e.FacebookID)
	add("instagram", e.Instagram)
	add("twitter", e.TwitterID)
	return m
}

func (p *Provider) Details(ctx context.Context, lot media.Lot, identifier string) (media.Details, error) {
	switch lot {
	case media.Movie:
		return p.movieDetails(ctx, identifier)
	case media.Show:
		return p.showDetails(ctx, identifier)
	default:
		return media.Details{}, fmt.Errorf("tmdb: unsupported lot %s", lot)
	}
}

type movieRecord struct {
	ID                  int            `json:"id"`
	Adult               bool           `json:"adult"`
	Runtime             int            `json:"runtime"`
	Title               string         `json:"title"`
	OriginalTitle       string         `json:"original_title"`
	Status              string         `json:"status"`
	Overview            string         `json:"overview"`
	PosterPath          string         `json:"poster_path"`
	BackdropPath        string         `json:"backdrop_path"`
	ReleaseDate         string         `json:"release_date"`
	VoteAverage         float64        `json:"vote_average"`
	Genres              []named        `json:"genres"`
	OriginalLanguage    string         `json:"original_language"`
	BelongsToCollection *collectionRef `json:"belongs_to_collection"`
	ProductionCompanies []companyRef   `json:"production_companies"`
}

func (p *Provider) movieDetails(ctx context.Context, identifier string) (media.Details, error) {
	var d media.Details
	id := url.PathEscape(identifier)
	var m movieRecord
	if err := p.get(ctx, "/movie/"+id, p.langParams(), &m); err != nil {
		return d, err
	}
	var credits creditsResponse
	if err := p.get(ctx, "/movie/"+id+"/credits", p.langParams(), &credits); err != nil {
		return d, err
	}
	var imgs imagesResponse
	if err := p.get(ctx, "/movie/"+id+"/images", nil, &imgs); err != nil {
		return d, err
	}
	var ext externalIDs
	if err := p.get(ctx, "/movie/"+id+"/external_ids", nil, &ext); err != nil {
		return d, err
	}
	suggestions, err := p.suggestions(ctx, "movie", id, media.Movie)
	if err != nil {
		return d, err
	}

	d = media.Details{
		Lot:              media.Movie,
		Source:           media.TMDB,
		Identifier:       identifier,
		Title:            m.Title,
		OriginalTitle:    m.OriginalTitle,
		Description:      common.StripHTML(m.Overview),
		PublishDate:      normDate(m.ReleaseDate),
		ProductionStatus: m.Status,
		ProviderRating:   rating(m.VoteAverage),
		IsNSFW:           m.Adult,
		OriginalLanguage: m.OriginalLanguage,
		SourceURL:        fmt.Sprintf("https://www.themoviedb.org/movie/%d-%s", m.ID, m.Title),
		Suggestions:      suggestions,
		ExternalIDs:      ext.values(),
	}
	d.PublishYear = common.Year(d.PublishDate)
	d.Specifics.Runtime = m.Runtime

	seen := map[string]bool{}
	addUnique(&d.Images, seen, p.image(m.PosterPath), p.image(m.BackdropPath))
	addImageList(&d.Images, seen, p, imgs.Posters)
	addImageList(&d.Images, seen, p, imgs.Backdrops)
	addImageList(&d.Images, seen, p, imgs.Logos)

	seenGenres := map[string]bool{}
	for _, g := range m.Genres {
		addUnique(&d.Genres, seenGenres, g.Name)
	}

	seenPeople := map[string]bool{}
	addPerson := func(c credit, role string) {
		if c.ID == 0 || c.Name == "" {
			return
		}
		ref := media.PersonRef{
			Source:     media.TMDB,
			Identifier: "person:" + strconv.Itoa(c.ID),
			Name:       c.Name,
			Role:       role,
			Character:  c.Character,
			Image:      p.image(c.ProfilePath),
		}
		key := ref.Identifier + "\x00" + ref.Role + "\x00" + ref.Character
		if seenPeople[key] {
			return
		}
		seenPeople[key] = true
		d.People = append(d.People, ref)
	}
	for _, c := range credits.Cast {
		role := c.KnownForDepartment
		if role == "" {
			role = "Acting"
		}
		addPerson(c, role)
	}
	for _, c := range credits.Crew {
		role := c.KnownForDepartment
		if role == "" {
			role = "Crew"
		}
		addPerson(c, role)
	}
	for _, c := range m.ProductionCompanies {
		if c.ID == 0 || c.Name == "" {
			continue
		}
		ref := media.PersonRef{
			Source:     media.TMDB,
			Identifier: "company:" + strconv.Itoa(c.ID),
			Name:       c.Name,
			Role:       "Production Company",
		}
		key := ref.Identifier + "\x00" + ref.Role
		if seenPeople[key] {
			continue
		}
		seenPeople[key] = true
		d.People = append(d.People, ref)
	}
	if m.BelongsToCollection != nil && m.BelongsToCollection.ID != 0 {
		title := m.BelongsToCollection.Name
		if title == "" {
			title = "Loading..."
		}
		d.Groups = append(d.Groups, media.GroupRef{
			Source:     media.TMDB,
			Identifier: strconv.Itoa(m.BelongsToCollection.ID),
			Title:      title,
		})
	}
	return d, nil
}

type showRecord struct {
	ID                  int          `json:"id"`
	Adult               bool         `json:"adult"`
	Name                string       `json:"name"`
	OriginalName        string       `json:"original_name"`
	Status              string       `json:"status"`
	Overview            string       `json:"overview"`
	PosterPath          string       `json:"poster_path"`
	BackdropPath        string       `json:"backdrop_path"`
	FirstAir            string       `json:"first_air_date"`
	VoteAverage         float64      `json:"vote_average"`
	Genres              []named      `json:"genres"`
	OriginalLanguage    string       `json:"original_language"`
	ProductionCompanies []companyRef `json:"production_companies"`
	Seasons             []struct {
		ID           int `json:"id"`
		SeasonNumber int `json:"season_number"`
	} `json:"seasons"`
}

type episodeRecord struct {
	ID            int      `json:"id"`
	Name          string   `json:"name"`
	EpisodeNumber int      `json:"episode_number"`
	Runtime       int      `json:"runtime"`
	Overview      string   `json:"overview"`
	AirDate       string   `json:"air_date"`
	StillPath     string   `json:"still_path"`
	GuestStars    []credit `json:"guest_stars"`
}

type seasonRecord struct {
	ID           int             `json:"id"`
	Name         string          `json:"name"`
	SeasonNumber int             `json:"season_number"`
	AirDate      string          `json:"air_date"`
	Overview     string          `json:"overview"`
	PosterPath   string          `json:"poster_path"`
	BackdropPath string          `json:"backdrop_path"`
	Episodes     []episodeRecord `json:"episodes"`
}

func (p *Provider) showDetails(ctx context.Context, identifier string) (media.Details, error) {
	var d media.Details
	id := url.PathEscape(identifier)
	var show showRecord
	if err := p.get(ctx, "/tv/"+id, p.langParams(), &show); err != nil {
		return d, err
	}
	var imgs imagesResponse
	if err := p.get(ctx, "/tv/"+id+"/images", nil, &imgs); err != nil {
		return d, err
	}
	var ext externalIDs
	if err := p.get(ctx, "/tv/"+id+"/external_ids", nil, &ext); err != nil {
		return d, err
	}
	suggestions, err := p.suggestions(ctx, "tv", id, media.Show)
	if err != nil {
		return d, err
	}

	d = media.Details{
		Lot:              media.Show,
		Source:           media.TMDB,
		Identifier:       identifier,
		Title:            show.Name,
		OriginalTitle:    show.OriginalName,
		Description:      common.StripHTML(show.Overview),
		PublishDate:      normDate(show.FirstAir),
		ProductionStatus: show.Status,
		ProviderRating:   rating(show.VoteAverage),
		IsNSFW:           show.Adult,
		OriginalLanguage: show.OriginalLanguage,
		SourceURL:        fmt.Sprintf("https://www.themoviedb.org/tv/%d-%s", show.ID, show.Name),
		Suggestions:      suggestions,
		ExternalIDs:      ext.values(),
	}
	d.PublishYear = common.Year(d.PublishDate)

	seen := map[string]bool{}
	addUnique(&d.Images, seen, p.image(show.PosterPath), p.image(show.BackdropPath))
	addImageList(&d.Images, seen, p, imgs.Posters)
	addImageList(&d.Images, seen, p, imgs.Backdrops)
	addImageList(&d.Images, seen, p, imgs.Logos)

	seenGenres := map[string]bool{}
	for _, g := range show.Genres {
		addUnique(&d.Genres, seenGenres, g.Name)
	}

	type countedPerson struct {
		ref   media.PersonRef
		count int
		order int
	}
	people := map[string]*countedPerson{}
	peopleOrder := []string{}
	addPerson := func(c credit, role string, count int) {
		if c.ID == 0 || c.Name == "" {
			return
		}
		ref := media.PersonRef{
			Source:     media.TMDB,
			Identifier: "person:" + strconv.Itoa(c.ID),
			Name:       c.Name,
			Role:       role,
			Character:  c.Character,
			Image:      p.image(c.ProfilePath),
		}
		key := ref.Identifier + "\x00" + ref.Role + "\x00" + ref.Character
		if cp, ok := people[key]; ok {
			cp.count += count
			return
		}
		cp := &countedPerson{ref: ref, count: count, order: len(peopleOrder)}
		people[key] = cp
		peopleOrder = append(peopleOrder, key)
	}

	seasons := []media.Season{}
	totalRuntime := 0
	for _, s := range show.Seasons {
		var season seasonRecord
		params := p.langParams()
		if err := p.get(ctx, fmt.Sprintf("/tv/%s/season/%d", id, s.SeasonNumber), params, &season); err != nil {
			return d, err
		}
		var seasonCredits creditsResponse
		if err := p.get(ctx, fmt.Sprintf("/tv/%s/season/%d/credits", id, s.SeasonNumber), params, &seasonCredits); err != nil {
			return d, err
		}
		// Ryot adds the season cast to each episode's guest stars so that
		// regulars are counted across the season.
		for i := range season.Episodes {
			season.Episodes[i].GuestStars = append(season.Episodes[i].GuestStars, seasonCredits.Cast...)
		}
		ms := media.Season{
			Number:      season.SeasonNumber,
			Name:        season.Name,
			PublishDate: normDate(season.AirDate),
			Image:       p.image(firstNonEmpty(season.PosterPath, season.BackdropPath)),
		}
		isSpecial := season.Name == "Specials" || season.Name == "Extras"
		for _, ep := range season.Episodes {
			ms.Episodes = append(ms.Episodes, media.Episode{
				Number:      ep.EpisodeNumber,
				Name:        ep.Name,
				PublishDate: normDate(ep.AirDate),
				Runtime:     ep.Runtime,
				Image:       p.image(ep.StillPath),
				Overview:    common.StripHTML(ep.Overview),
			})
			if !isSpecial {
				totalRuntime += ep.Runtime
			}
			for _, g := range ep.GuestStars {
				role := g.KnownForDepartment
				if role == "" {
					role = "Acting"
				}
				addPerson(g, role, 1)
			}
		}
		seasons = append(seasons, ms)
	}
	sort.SliceStable(seasons, func(i, j int) bool { return seasons[i].Number < seasons[j].Number })
	d.Specifics.Seasons = seasons
	if totalRuntime > 0 {
		d.Specifics.Runtime = totalRuntime
	}

	ordered := make([]*countedPerson, 0, len(peopleOrder))
	for _, k := range peopleOrder {
		ordered = append(ordered, people[k])
	}
	sort.SliceStable(ordered, func(i, j int) bool { return ordered[i].count > ordered[j].count })
	for _, cp := range ordered {
		d.People = append(d.People, cp.ref)
	}
	for _, c := range show.ProductionCompanies {
		if c.ID == 0 || c.Name == "" {
			continue
		}
		d.People = append(d.People, media.PersonRef{
			Source:     media.TMDB,
			Identifier: "company:" + strconv.Itoa(c.ID),
			Name:       c.Name,
			Role:       "Production Company",
		})
	}
	return d, nil
}

func (p *Provider) suggestions(ctx context.Context, mediaType, identifier string, lot media.Lot) ([]media.SearchItem, error) {
	var out []media.SearchItem
	for page := 1; page <= maxPageCnt; page++ {
		params := p.langParams()
		params.Set("page", strconv.Itoa(page))
		var r tmdbList
		if err := p.get(ctx, "/"+mediaType+"/"+identifier+"/recommendations", params, &r); err != nil {
			return nil, err
		}
		for _, e := range r.Results {
			out = append(out, media.SearchItem{
				Lot:         lot,
				Source:      media.TMDB,
				Identifier:  strconv.Itoa(e.ID),
				Title:       e.title(),
				Image:       p.image(e.PosterPath),
				PublishYear: common.Year(e.date()),
			})
		}
		if page >= r.TotalPages || len(r.Results) == 0 {
			break
		}
	}
	return out, nil
}

type collectionRecord struct {
	ID           int         `json:"id"`
	Name         string      `json:"name"`
	Overview     string      `json:"overview"`
	PosterPath   string      `json:"poster_path"`
	BackdropPath string      `json:"backdrop_path"`
	Parts        []tmdbEntry `json:"parts"`
}

func (p *Provider) GroupDetails(ctx context.Context, lot media.Lot, identifier string) (media.GroupDetails, error) {
	var out media.GroupDetails
	id := url.PathEscape(identifier)
	var c collectionRecord
	if err := p.get(ctx, "/collection/"+id, p.langParams(), &c); err != nil {
		return out, err
	}
	var imgs imagesResponse
	if err := p.get(ctx, "/collection/"+id+"/images", nil, &imgs); err != nil {
		return out, err
	}
	title := strings.TrimSuffix(c.Name, " Collection")
	out = media.GroupDetails{
		Lot:         media.Movie,
		Source:      media.TMDB,
		Identifier:  identifier,
		Title:       title,
		Description: common.StripHTML(c.Overview),
		SourceURL:   fmt.Sprintf("https://www.themoviedb.org/collections/%s-%s", identifier, title),
	}
	seen := map[string]bool{}
	addUnique(&out.Images, seen, p.image(c.PosterPath), p.image(c.BackdropPath))
	addImageList(&out.Images, seen, p, imgs.Posters)
	addImageList(&out.Images, seen, p, imgs.Backdrops)
	addImageList(&out.Images, seen, p, imgs.Logos)
	for _, part := range c.Parts {
		out.Items = append(out.Items, media.SearchItem{
			Lot:         media.Movie,
			Source:      media.TMDB,
			Identifier:  strconv.Itoa(part.ID),
			Title:       part.title(),
			Image:       p.image(part.PosterPath),
			PublishYear: common.Year(part.ReleaseDate),
		})
	}
	return out, nil
}

type personRecord struct {
	ID           int    `json:"id"`
	Name         string `json:"name"`
	Biography    string `json:"biography"`
	Description  string `json:"description"`
	Homepage     string `json:"homepage"`
	Birthday     string `json:"birthday"`
	Deathday     string `json:"deathday"`
	PlaceOfBirth string `json:"place_of_birth"`
	Origin       string `json:"origin_country"`
	Headquarters string `json:"headquarters"`
	Gender       int    `json:"gender"`
	ProfilePath  string `json:"profile_path"`
	LogoPath     string `json:"logo_path"`
}

// TellsNewWorks: TMDB lists films and shows before they are out.
func (p *Provider) TellsNewWorks() bool { return true }

func (p *Provider) PersonDetails(ctx context.Context, identifier string) (media.PersonDetails, error) {
	var out media.PersonDetails
	kind, idStr, ok := strings.Cut(identifier, ":")
	if !ok {
		kind, idStr = "person", identifier
	}
	if kind != "person" && kind != "company" {
		return out, media.ErrNotFound
	}
	if _, err := strconv.Atoi(strings.TrimSpace(idStr)); err != nil {
		return out, media.ErrNotFound
	}
	id := url.PathEscape(idStr)
	var pr personRecord
	if err := p.get(ctx, "/"+kind+"/"+id, p.langParams(), &pr); err != nil {
		return out, err
	}
	var imgs imagesResponse
	if err := p.get(ctx, "/"+kind+"/"+id+"/images", nil, &imgs); err != nil {
		return out, err
	}
	out = media.PersonDetails{
		Source:     media.TMDB,
		Identifier: identifier,
		Name:       pr.Name,
		Website:    pr.Homepage,
		BirthDate:  normDate(pr.Birthday),
		DeathDate:  normDate(pr.Deathday),
		Place:      firstNonEmpty(pr.PlaceOfBirth, pr.Origin, pr.Headquarters),
		SourceURL:  fmt.Sprintf("https://www.themoviedb.org/%s/%s-%s", kind, idStr, pr.Name),
	}
	desc := firstNonEmpty(pr.Description, pr.Biography)
	out.Description = strings.TrimSpace(common.StripHTML(desc))
	switch pr.Gender {
	case 1:
		out.Gender = "Female"
	case 2:
		out.Gender = "Male"
	case 3:
		out.Gender = "Non-Binary"
	}

	seen := map[string]bool{}
	if kind == "person" {
		addUnique(&out.Images, seen, p.image(pr.ProfilePath))
	} else {
		addUnique(&out.Images, seen, p.image(pr.LogoPath))
	}
	addImageList(&out.Images, seen, p, imgs.Posters)
	addImageList(&out.Images, seen, p, imgs.Backdrops)
	addImageList(&out.Images, seen, p, imgs.Logos)
	addImageList(&out.Images, seen, p, imgs.Profiles)

	if kind == "company" {
		works, err := p.companyWorks(ctx, idStr)
		if err != nil {
			return out, err
		}
		out.Works = works
		return out, nil
	}

	var credits creditsResponse
	if err := p.get(ctx, "/person/"+id+"/combined_credits", p.langParams(), &credits); err != nil {
		return out, err
	}
	seenWorks := map[string]bool{}
	addWork := func(c credit) {
		if c.ID == 0 || c.MediaType == "" {
			return
		}
		var lot media.Lot
		title := c.Title
		date := c.ReleaseDate
		switch c.MediaType {
		case "movie":
			lot = media.Movie
		case "tv":
			lot = media.Show
			if title == "" {
				title = c.Name
			}
			if date == "" {
				date = c.FirstAir
			}
		default:
			return
		}
		if title == "" {
			title = c.Title
		}
		role := c.Job
		if role == "" {
			role = "Actor"
		}
		item := media.SearchItem{
			Lot:         lot,
			Source:      media.TMDB,
			Identifier:  strconv.Itoa(c.ID),
			Title:       title,
			Image:       p.image(c.PosterPath),
			PublishYear: common.Year(date),
		}
		key := string(lot) + "\x00" + item.Identifier + "\x00" + role + "\x00" + c.Character
		if seenWorks[key] {
			return
		}
		seenWorks[key] = true
		out.Works = append(out.Works, media.PersonWork{Item: item, Role: role, Character: c.Character, Release: normDate(date),
			Minor: role == "Thanks" || strings.HasPrefix(c.Character, "Self")})
	}
	for _, c := range credits.Crew {
		addWork(c)
	}
	for _, c := range credits.Cast {
		addWork(c)
	}
	return out, nil
}

func (p *Provider) companyWorks(ctx context.Context, id string) ([]media.PersonWork, error) {
	var out []media.PersonWork
	for _, mediaType := range []struct {
		path string
		lot  media.Lot
		// only some pages are read, so the newest have to come first
		newest string
	}{
		{"movie", media.Movie, "primary_release_date.desc"},
		{"tv", media.Show, "first_air_date.desc"},
	} {
		for page := 1; page <= maxPageCnt; page++ {
			params := p.langParams()
			params.Set("with_companies", id)
			params.Set("sort_by", mediaType.newest)
			params.Set("page", strconv.Itoa(page))
			var r tmdbList
			if err := p.get(ctx, "/discover/"+mediaType.path, params, &r); err != nil {
				return nil, err
			}
			for _, e := range r.Results {
				out = append(out, media.PersonWork{
					Item: media.SearchItem{
						Lot:         mediaType.lot,
						Source:      media.TMDB,
						Identifier:  strconv.Itoa(e.ID),
						Title:       e.title(),
						Image:       p.image(e.PosterPath),
						PublishYear: common.Year(e.date()),
					},
					Role:    "Production Company",
					Release: normDate(e.date()),
				})
			}
			if page >= r.TotalPages || len(r.Results) == 0 {
				break
			}
		}
	}
	return out, nil
}

func addUnique(dst *[]string, seen map[string]bool, vals ...string) {
	for _, v := range vals {
		if v == "" || seen[v] {
			continue
		}
		seen[v] = true
		*dst = append(*dst, v)
	}
}

func addImageList(dst *[]string, seen map[string]bool, p *Provider, entries []imageEntry) {
	for _, e := range entries {
		addUnique(dst, seen, p.image(e.FilePath))
	}
}

func rating(v float64) float64 {
	if v == 0 {
		return 0
	}
	return v * 10
}

func normDate(s string) string {
	s = strings.TrimSpace(s)
	if len(s) >= 10 && s[4] == '-' && s[7] == '-' {
		d := s[:10]
		if common.Year(d) > 0 {
			return d
		}
	}
	return ""
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if v != "" {
			return v
		}
	}
	return ""
}
