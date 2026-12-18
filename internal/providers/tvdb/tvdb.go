// Package tvdb provides movies and shows from TheTVDB (v4 API).
package tvdb

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/rurutheGeek/ikki/internal/media"
	"github.com/rurutheGeek/ikki/internal/providers/common"
)

const (
	apiBase  = "https://api4.thetvdb.com/v4"
	pageSize = 20
	tokenTTL = 30 * 24 * time.Hour
)

type Provider struct {
	apiKey string

	mu      sync.Mutex
	token   string
	expires time.Time
}

func New(apiKey string) *Provider { return &Provider{apiKey: apiKey} }

func (p *Provider) Source() media.Source { return media.TVDB }
func (p *Provider) Lots() []media.Lot    { return []media.Lot{media.Movie, media.Show} }

func (p *Provider) ensureToken(ctx context.Context) (string, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.token != "" && time.Now().Before(p.expires) {
		return p.token, nil
	}
	var resp struct {
		Data struct {
			Token string `json:"token"`
		} `json:"data"`
	}
	if err := common.Do(ctx, http.MethodPost, apiBase+"/login", nil, map[string]string{"apikey": p.apiKey}, &resp); err != nil {
		return "", err
	}
	if resp.Data.Token == "" {
		return "", fmt.Errorf("tvdb: login returned no token")
	}
	p.token = resp.Data.Token
	p.expires = time.Now().Add(tokenTTL)
	return p.token, nil
}

func (p *Provider) invalidateToken() {
	p.mu.Lock()
	p.token = ""
	p.expires = time.Time{}
	p.mu.Unlock()
}

func (p *Provider) get(ctx context.Context, path string, params url.Values, out any) error {
	u := apiBase + path
	if len(params) > 0 {
		u += "?" + params.Encode()
	}
	for attempt := 0; attempt < 2; attempt++ {
		token, err := p.ensureToken(ctx)
		if err != nil {
			return err
		}
		err = common.GetJSON(ctx, u, map[string]string{"Authorization": "Bearer " + token}, out)
		if err == nil {
			return nil
		}
		msg := strings.ToLower(err.Error())
		if attempt == 0 && (strings.Contains(msg, "401") || strings.Contains(msg, "unauthorized")) {
			p.invalidateToken()
			continue
		}
		return err
	}
	return fmt.Errorf("tvdb: unauthorized")
}

type apiResp[T any] struct {
	Status string `json:"status"`
	Data   T      `json:"data"`
}

func getData[T any](ctx context.Context, p *Provider, path string, params url.Values) (T, error) {
	var r apiResp[T]
	var zero T
	if err := p.get(ctx, path, params, &r); err != nil {
		return zero, err
	}
	if r.Status != "" && r.Status != "success" {
		return zero, fmt.Errorf("tvdb: %s", r.Status)
	}
	return r.Data, nil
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

type named struct {
	Name string `json:"name"`
}

type artwork struct {
	Image string `json:"image"`
}

type recordInfo struct {
	Name  string `json:"name"`
	Image string `json:"image"`
	Year  string `json:"year"`
}

type character struct {
	Name         string      `json:"name"`
	PeopleID     int         `json:"peopleId"`
	PeopleType   string      `json:"peopleType"`
	PersonName   string      `json:"personName"`
	PersonImgURL string      `json:"personImgURL"`
	Image        string      `json:"image"`
	MovieID      *int        `json:"movieId"`
	SeriesID     *int        `json:"seriesId"`
	Movie        *recordInfo `json:"movie"`
	Series       *recordInfo `json:"series"`
}

type companyType struct {
	CompanyTypeName string `json:"companyTypeName"`
}

type company struct {
	ID          int          `json:"id"`
	Name        string       `json:"name"`
	CompanyType *companyType `json:"companyType"`
}

type companies struct {
	Studio         []company `json:"studio"`
	Network        []company `json:"network"`
	Production     []company `json:"production"`
	Distributor    []company `json:"distributor"`
	SpecialEffects []company `json:"special_effects"`
}

type remoteID struct {
	ID         string `json:"id"`
	SourceName string `json:"sourceName"`
}

type release struct {
	Country string `json:"country"`
	Date    string `json:"date"`
	Detail  string `json:"detail"`
}

type status struct {
	Name string `json:"name"`
}

type listBase struct {
	ID              int    `json:"id"`
	Name            string `json:"name"`
	Overview        string `json:"overview"`
	Image           string `json:"image"`
	IsOfficial      bool   `json:"isOfficial"`
	IsOfficialSnake bool   `json:"is_official"`
}

func (l listBase) official() bool {
	return l.IsOfficial || l.IsOfficialSnake
}

type searchResult struct {
	TvdbID   flexString `json:"tvdb_id"`
	ID       flexString `json:"id"`
	ObjectID flexString `json:"objectID"`
	Name     string     `json:"name"`
	Title    string     `json:"title"`
	Poster   string     `json:"poster"`
	ImageURL string     `json:"image_url"`
	Thumb    string     `json:"thumbnail"`
	Year     string     `json:"year"`
}

func (p *Provider) Search(ctx context.Context, lot media.Lot, query string, page int) (media.SearchResults, error) {
	var out media.SearchResults
	if page < 1 {
		page = 1
	}
	var searchType string
	switch lot {
	case media.Movie:
		searchType = "movie"
	case media.Show:
		searchType = "series"
	default:
		return out, fmt.Errorf("tvdb: unsupported lot %s", lot)
	}
	offset := (page - 1) * pageSize
	params := url.Values{}
	params.Set("query", query)
	params.Set("type", searchType)
	params.Set("offset", strconv.Itoa(offset))
	params.Set("limit", strconv.Itoa(pageSize))
	var r struct {
		Status string         `json:"status"`
		Data   []searchResult `json:"data"`
		Links  *struct {
			Next       string `json:"next"`
			TotalItems int    `json:"total_items"`
		} `json:"links"`
	}
	if err := p.get(ctx, "/search", params, &r); err != nil {
		return out, err
	}
	if r.Status != "" && r.Status != "success" {
		return out, fmt.Errorf("tvdb: %s", r.Status)
	}
	for _, d := range r.Data {
		id := string(d.TvdbID)
		if id == "" {
			id = string(d.ID)
		}
		if id == "" {
			id = string(d.ObjectID)
		}
		if id == "" {
			continue
		}
		title := d.Title
		if title == "" {
			title = d.Name
		}
		img := d.Poster
		if img == "" {
			img = d.ImageURL
		}
		if img == "" {
			img = d.Thumb
		}
		out.Items = append(out.Items, media.SearchItem{
			Lot:         lot,
			Source:      media.TVDB,
			Identifier:  id,
			Title:       title,
			Image:       img,
			PublishYear: common.Year(strings.TrimSpace(d.Year)),
		})
	}
	out.Total = len(out.Items)
	out.HasNext = len(out.Items) >= pageSize
	if r.Links != nil {
		if r.Links.TotalItems > 0 {
			out.Total = r.Links.TotalItems
		}
		out.HasNext = r.Links.Next != "" || offset+len(out.Items) < out.Total
	}
	return out, nil
}

func (p *Provider) Details(ctx context.Context, lot media.Lot, identifier string) (media.Details, error) {
	switch lot {
	case media.Movie:
		return p.movieDetails(ctx, identifier)
	case media.Show:
		return p.showDetails(ctx, identifier)
	default:
		return media.Details{}, fmt.Errorf("tvdb: unsupported lot %s", lot)
	}
}

type movieRecord struct {
	ID                    int         `json:"id"`
	Name                  string      `json:"name"`
	Title                 string      `json:"title"`
	Slug                  string      `json:"slug"`
	Image                 string      `json:"image"`
	ImageURL              string      `json:"image_url"`
	Year                  string      `json:"year"`
	Overview              string      `json:"overview"`
	FirstAired            string      `json:"firstAired"`
	FirstRelease          *release    `json:"first_release"`
	FirstReleaseCamel     *release    `json:"firstRelease"`
	Releases              []release   `json:"releases"`
	Runtime               *int        `json:"runtime"`
	AverageRuntime        *int        `json:"averageRuntime"`
	OriginalLanguage      string      `json:"originalLanguage"`
	OriginalLanguageSnake string      `json:"original_language"`
	Genres                []named     `json:"genres"`
	Artworks              []artwork   `json:"artworks"`
	Characters            []character `json:"characters"`
	Companies             *companies  `json:"companies"`
	Lists                 []listBase  `json:"lists"`
	Status                *status     `json:"status"`
	RemoteIDs             []remoteID  `json:"remoteIds"`
}

func (r movieRecord) date() string {
	if d := normDate(r.FirstAired); d != "" {
		return d
	}
	if r.FirstRelease != nil {
		if d := normDate(r.FirstRelease.Date); d != "" {
			return d
		}
	}
	if r.FirstReleaseCamel != nil {
		if d := normDate(r.FirstReleaseCamel.Date); d != "" {
			return d
		}
	}
	for _, rel := range r.Releases {
		if d := normDate(rel.Date); d != "" {
			return d
		}
	}
	return ""
}

func (p *Provider) movieDetails(ctx context.Context, identifier string) (media.Details, error) {
	var d media.Details
	path := "/movies/" + url.PathEscape(identifier) + "/extended"
	m, err := getData[movieRecord](ctx, p, path, nil)
	if err != nil {
		return d, err
	}
	title := firstNonEmpty(m.Name, m.Title)
	slug := firstNonEmpty(m.Slug, identifier)
	statusName := ""
	if m.Status != nil {
		statusName = m.Status.Name
	}
	d = media.Details{
		Lot:              media.Movie,
		Source:           media.TVDB,
		Identifier:       identifier,
		Title:            title,
		Description:      common.StripHTML(m.Overview),
		PublishDate:      m.date(),
		ProductionStatus: statusName,
		OriginalLanguage: firstNonEmpty(m.OriginalLanguage, m.OriginalLanguageSnake),
		SourceURL:        "https://thetvdb.com/movies/" + slug,
		ExternalIDs:      externalIDs(m.RemoteIDs, strconv.Itoa(m.ID)),
	}
	d.PublishYear = parseYear(m.Year)
	if d.PublishYear == 0 {
		d.PublishYear = common.Year(d.PublishDate)
	}
	runtime := intVal(m.Runtime)
	if runtime == 0 {
		runtime = intVal(m.AverageRuntime)
	}
	d.Specifics.Runtime = runtime

	seen := map[string]bool{}
	for _, a := range m.Artworks {
		addUnique(&d.Images, seen, a.Image)
	}
	addUnique(&d.Images, seen, m.Image, m.ImageURL)

	seenGenres := map[string]bool{}
	for _, g := range m.Genres {
		addUnique(&d.Genres, seenGenres, g.Name)
	}

	seenPeople := map[string]bool{}
	for _, chr := range m.Characters {
		if chr.PeopleID == 0 || chr.PersonName == "" {
			continue
		}
		role := chr.PeopleType
		if role == "" {
			role = "Actor"
		}
		addPersonRef(&d.People, seenPeople, media.PersonRef{
			Source:     media.TVDB,
			Identifier: "person:" + strconv.Itoa(chr.PeopleID),
			Name:       chr.PersonName,
			Role:       role,
			Character:  chr.Name,
			Image:      chr.PersonImgURL,
		})
	}
	if m.Companies != nil {
		addCompanies := func(list []company, role string) {
			for _, c := range list {
				if c.ID == 0 || c.Name == "" {
					continue
				}
				addPersonRef(&d.People, seenPeople, media.PersonRef{
					Source:     media.TVDB,
					Identifier: "company:" + strconv.Itoa(c.ID),
					Name:       c.Name,
					Role:       role,
				})
			}
		}
		addCompanies(m.Companies.Studio, "Studio")
		addCompanies(m.Companies.Network, "Network")
		addCompanies(m.Companies.Distributor, "Distributor")
		addCompanies(m.Companies.Production, "Production Company")
		addCompanies(m.Companies.SpecialEffects, "Special Effects")
	}
	for _, l := range m.Lists {
		if !l.official() || l.ID == 0 {
			continue
		}
		ref := media.GroupRef{
			Source:     media.TVDB,
			Identifier: strconv.Itoa(l.ID),
			Title:      l.Name,
		}
		if l.Image != "" {
			ref.Images = []string{l.Image}
		}
		d.Groups = append(d.Groups, ref)
	}
	return d, nil
}

type seasonType struct {
	Type string `json:"type"`
	Name string `json:"name"`
}

type seasonBase struct {
	ID     int         `json:"id"`
	Number int         `json:"number"`
	Name   string      `json:"name"`
	Image  string      `json:"image"`
	Year   string      `json:"year"`
	Type   *seasonType `json:"type"`
}

type episodeBase struct {
	ID       int    `json:"id"`
	Number   int    `json:"number"`
	Name     string `json:"name"`
	Runtime  *int   `json:"runtime"`
	Aired    string `json:"aired"`
	Image    string `json:"image"`
	Overview string `json:"overview"`
}

type seasonRecord struct {
	ID        int           `json:"id"`
	Number    int           `json:"number"`
	Name      string        `json:"name"`
	Image     string        `json:"image"`
	Year      string        `json:"year"`
	ImageType int           `json:"imageType"`
	Type      *seasonType   `json:"type"`
	Episodes  []episodeBase `json:"episodes"`
	Artwork   []artwork     `json:"artwork"`
}

type seriesRecord struct {
	ID                    int          `json:"id"`
	Name                  string       `json:"name"`
	Slug                  string       `json:"slug"`
	Year                  string       `json:"year"`
	Image                 string       `json:"image"`
	Overview              string       `json:"overview"`
	FirstAired            string       `json:"firstAired"`
	OriginalLanguage      string       `json:"originalLanguage"`
	OriginalLanguageSnake string       `json:"original_language"`
	Genres                []named      `json:"genres"`
	Artworks              []artwork    `json:"artworks"`
	Characters            []character  `json:"characters"`
	Companies             []company    `json:"companies"`
	Status                *status      `json:"status"`
	RemoteIDs             []remoteID   `json:"remoteIds"`
	Seasons               []seasonBase `json:"seasons"`
}

func (p *Provider) showDetails(ctx context.Context, identifier string) (media.Details, error) {
	var d media.Details
	path := "/series/" + url.PathEscape(identifier) + "/extended"
	s, err := getData[seriesRecord](ctx, p, path, nil)
	if err != nil {
		return d, err
	}
	statusName := ""
	if s.Status != nil {
		statusName = s.Status.Name
	}
	slug := firstNonEmpty(s.Slug, identifier)
	tvdbID := identifier
	if s.ID != 0 {
		tvdbID = strconv.Itoa(s.ID)
	}
	d = media.Details{
		Lot:              media.Show,
		Source:           media.TVDB,
		Identifier:       identifier,
		Title:            s.Name,
		Description:      common.StripHTML(s.Overview),
		PublishDate:      normDate(s.FirstAired),
		ProductionStatus: statusName,
		OriginalLanguage: firstNonEmpty(s.OriginalLanguage, s.OriginalLanguageSnake),
		SourceURL:        "https://thetvdb.com/series/" + slug,
		ExternalIDs:      externalIDs(s.RemoteIDs, tvdbID),
	}
	d.PublishYear = parseYear(s.Year)
	if d.PublishYear == 0 {
		d.PublishYear = common.Year(d.PublishDate)
	}

	seen := map[string]bool{}
	for _, a := range s.Artworks {
		addUnique(&d.Images, seen, a.Image)
	}
	addUnique(&d.Images, seen, s.Image)

	seenGenres := map[string]bool{}
	for _, g := range s.Genres {
		addUnique(&d.Genres, seenGenres, g.Name)
	}

	seenPeople := map[string]bool{}
	for _, chr := range s.Characters {
		if chr.PeopleID == 0 || chr.PersonName == "" {
			continue
		}
		role := chr.PeopleType
		if role == "" {
			role = "Actor"
		}
		addPersonRef(&d.People, seenPeople, media.PersonRef{
			Source:     media.TVDB,
			Identifier: "person:" + strconv.Itoa(chr.PeopleID),
			Name:       chr.PersonName,
			Role:       role,
			Character:  chr.Name,
			Image:      chr.PersonImgURL,
		})
	}
	for _, c := range s.Companies {
		if c.ID == 0 || c.Name == "" {
			continue
		}
		role := "Company"
		if c.CompanyType != nil && c.CompanyType.CompanyTypeName != "" {
			role = c.CompanyType.CompanyTypeName
		}
		addPersonRef(&d.People, seenPeople, media.PersonRef{
			Source:     media.TVDB,
			Identifier: "company:" + strconv.Itoa(c.ID),
			Name:       c.Name,
			Role:       role,
		})
	}

	seenNum := map[int]bool{}
	var seasons []seasonRecord
	for _, sb := range s.Seasons {
		if seenNum[sb.Number] {
			continue
		}
		seenNum[sb.Number] = true
		sp := "/seasons/" + strconv.Itoa(sb.ID) + "/extended"
		sr, err := getData[seasonRecord](ctx, p, sp, nil)
		if err != nil {
			return d, err
		}
		seasons = append(seasons, sr)
	}
	sort.SliceStable(seasons, func(i, j int) bool { return seasons[i].Number < seasons[j].Number })

	totalRuntime := 0
	for _, sr := range seasons {
		if sr.Type != nil && sr.Type.Type != "" && sr.Type.Type != "official" {
			continue
		}
		name := fmt.Sprintf("Season %d", sr.Number)
		publishDate := ""
		if y := parseYear(sr.Year); y > 0 {
			publishDate = common.Date(y, 1, 1)
		}
		img := sr.Image
		if img == "" && len(sr.Artwork) > 0 {
			img = sr.Artwork[0].Image
		}
		ms := media.Season{
			Number:      sr.Number,
			Name:        name,
			PublishDate: publishDate,
			Image:       img,
		}
		for _, ep := range sr.Episodes {
			runtime := intVal(ep.Runtime)
			totalRuntime += runtime
			ms.Episodes = append(ms.Episodes, media.Episode{
				Number:      ep.Number,
				Name:        ep.Name,
				PublishDate: normDate(ep.Aired),
				Runtime:     runtime,
				Image:       ep.Image,
				Overview:    common.StripHTML(ep.Overview),
			})
		}
		d.Specifics.Seasons = append(d.Specifics.Seasons, ms)
	}
	if totalRuntime > 0 {
		d.Specifics.Runtime = totalRuntime
	}
	return d, nil
}

type listEntity struct {
	Order   int    `json:"order"`
	MovieID *int   `json:"movieId"`
	Name    string `json:"name"`
	Image   string `json:"image"`
}

type listExtended struct {
	ID         int          `json:"id"`
	Name       string       `json:"name"`
	Overview   string       `json:"overview"`
	Image      string       `json:"image"`
	URL        string       `json:"url"`
	IsOfficial bool         `json:"isOfficial"`
	Entities   []listEntity `json:"entities"`
}

func (p *Provider) GroupDetails(ctx context.Context, lot media.Lot, identifier string) (media.GroupDetails, error) {
	var out media.GroupDetails
	path := "/lists/" + url.PathEscape(identifier) + "/extended"
	l, err := getData[listExtended](ctx, p, path, nil)
	if err != nil {
		return out, err
	}
	title := l.Name
	if title == "" {
		title = "Unnamed List"
	}
	out = media.GroupDetails{
		Lot:         media.Movie,
		Source:      media.TVDB,
		Identifier:  identifier,
		Title:       title,
		Description: common.StripHTML(l.Overview),
	}
	if l.Image != "" {
		out.Images = []string{l.Image}
	}
	if l.URL != "" {
		out.SourceURL = "https://thetvdb.com/lists/" + l.URL
	}
	entities := append([]listEntity(nil), l.Entities...)
	sort.SliceStable(entities, func(i, j int) bool { return entities[i].Order < entities[j].Order })
	for _, e := range entities {
		if e.MovieID == nil {
			continue
		}
		itemTitle := e.Name
		if itemTitle == "" {
			itemTitle = "Loading..."
		}
		out.Items = append(out.Items, media.SearchItem{
			Lot:        media.Movie,
			Source:     media.TVDB,
			Identifier: strconv.Itoa(*e.MovieID),
			Title:      itemTitle,
			Image:      e.Image,
		})
	}
	return out, nil
}

type biography struct {
	Biography string `json:"biography"`
	Language  string `json:"language"`
}

type personRecord struct {
	ID          int         `json:"id"`
	Name        string      `json:"name"`
	Slug        string      `json:"slug"`
	Image       string      `json:"image"`
	Birth       string      `json:"birth"`
	Death       string      `json:"death"`
	BirthPlace  string      `json:"birthPlace"`
	Gender      int         `json:"gender"`
	Biographies []biography `json:"biographies"`
	Characters  []character `json:"characters"`
}

type companyRecord struct {
	ID      int    `json:"id"`
	Name    string `json:"name"`
	Slug    string `json:"slug"`
	Country string `json:"country"`
	Image   string `json:"image"`
}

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
	if kind == "company" {
		return p.companyDetails(ctx, identifier, idStr)
	}
	return p.personDetails(ctx, identifier, idStr)
}

func (p *Provider) companyDetails(ctx context.Context, identifier, id string) (media.PersonDetails, error) {
	var out media.PersonDetails
	path := "/companies/" + url.PathEscape(id)
	c, err := getData[companyRecord](ctx, p, path, nil)
	if err != nil {
		return out, err
	}
	out = media.PersonDetails{
		Source:     media.TVDB,
		Identifier: identifier,
		Name:       c.Name,
		Place:      c.Country,
	}
	if c.Country != "" {
		out.Description = "Company from " + c.Country
	}
	if c.Slug != "" {
		out.SourceURL = "https://www.thetvdb.com/companies/" + c.Slug
	}
	if c.Image != "" {
		out.Images = []string{c.Image}
	}
	return out, nil
}

func (p *Provider) personDetails(ctx context.Context, identifier, id string) (media.PersonDetails, error) {
	var out media.PersonDetails
	path := "/people/" + url.PathEscape(id) + "/extended"
	pr, err := getData[personRecord](ctx, p, path, nil)
	if err != nil {
		return out, err
	}
	desc := ""
	for _, b := range pr.Biographies {
		if b.Biography != "" {
			desc = b.Biography
			break
		}
	}
	slug := firstNonEmpty(pr.Slug, id)
	out = media.PersonDetails{
		Source:      media.TVDB,
		Identifier:  identifier,
		Name:        pr.Name,
		Description: common.StripHTML(desc),
		BirthDate:   normDate(pr.Birth),
		DeathDate:   normDate(pr.Death),
		Place:       pr.BirthPlace,
		SourceURL:   "https://www.thetvdb.com/people/" + slug,
	}
	switch pr.Gender {
	case 1:
		out.Gender = "Male"
	case 2:
		out.Gender = "Female"
	case 3:
		out.Gender = "Other"
	}
	if pr.Image != "" {
		out.Images = []string{pr.Image}
	}
	seenWorks := map[string]bool{}
	for _, chr := range pr.Characters {
		role := chr.PeopleType
		if role == "" {
			role = "Actor"
		}
		if chr.MovieID != nil {
			info := chr.Movie
			if info == nil {
				info = &recordInfo{}
			}
			item := media.SearchItem{
				Lot:         media.Movie,
				Source:      media.TVDB,
				Identifier:  strconv.Itoa(*chr.MovieID),
				Title:       info.Name,
				Image:       info.Image,
				PublishYear: parseYear(info.Year),
			}
			key := "movie\x00" + item.Identifier + "\x00" + role + "\x00" + chr.Name
			if !seenWorks[key] {
				seenWorks[key] = true
				out.Works = append(out.Works, media.PersonWork{Item: item, Role: role, Character: chr.Name})
			}
		}
		if chr.SeriesID != nil {
			info := chr.Series
			if info == nil {
				info = &recordInfo{}
			}
			item := media.SearchItem{
				Lot:         media.Show,
				Source:      media.TVDB,
				Identifier:  strconv.Itoa(*chr.SeriesID),
				Title:       info.Name,
				Image:       info.Image,
				PublishYear: parseYear(info.Year),
			}
			key := "show\x00" + item.Identifier + "\x00" + role + "\x00" + chr.Name
			if !seenWorks[key] {
				seenWorks[key] = true
				out.Works = append(out.Works, media.PersonWork{Item: item, Role: role, Character: chr.Name})
			}
		}
	}
	return out, nil
}

func externalIDs(remote []remoteID, tvdbID string) map[string]string {
	m := map[string]string{}
	if tvdbID != "" && tvdbID != "0" {
		m["tvdb"] = tvdbID
	}
	for _, r := range remote {
		if r.ID == "" || r.SourceName == "" {
			continue
		}
		key := strings.ToLower(strings.TrimSpace(r.SourceName))
		if key == "" {
			continue
		}
		if _, ok := m[key]; !ok {
			m[key] = r.ID
		}
	}
	return m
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

func addPersonRef(dst *[]media.PersonRef, seen map[string]bool, ref media.PersonRef) {
	key := ref.Identifier + "\x00" + ref.Role + "\x00" + ref.Character
	if seen[key] {
		return
	}
	seen[key] = true
	*dst = append(*dst, ref)
}

func intVal(v *int) int {
	if v == nil || *v < 0 {
		return 0
	}
	return *v
}

func parseYear(s string) int {
	s = strings.TrimSpace(s)
	if len(s) < 4 {
		return 0
	}
	return common.Year(s)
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
