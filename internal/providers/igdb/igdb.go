// Package igdb provides video games from IGDB. It needs a Twitch application
// client ID and secret: the app access token is fetched with the client
// credentials grant and cached until it expires.
package igdb

import (
	"context"
	"fmt"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"

	"github.com/rurutheGeek/ikki/internal/media"
	"github.com/rurutheGeek/ikki/internal/providers/common"
)

const (
	imageBase = "https://images.igdb.com/igdb/image/upload/t_original"
	pageSize  = 20
)

// variables so tests can point them at a local server
var (
	endpoint = "https://api.igdb.com/v4"
	authURL  = "https://id.twitch.tv/oauth2/token"
)

type Provider struct {
	clientID     string
	clientSecret string

	mu       sync.Mutex
	token    string
	expireAt time.Time
}

func New(clientID, clientSecret string) *Provider {
	return &Provider{clientID: clientID, clientSecret: clientSecret}
}

func (p *Provider) Source() media.Source { return media.IGDB }
func (p *Provider) Lots() []media.Lot    { return []media.Lot{media.VideoGame} }

type image struct {
	ImageID string `json:"image_id"`
}

type named struct {
	ID   int    `json:"id"`
	Name string `json:"name"`
}

type releaseDate struct {
	Date     int64  `json:"date"`
	Platform *named `json:"platform"`
}

type company struct {
	ID          int    `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description"`
	Logo        *image `json:"logo"`
	Websites    []struct {
		URL string `json:"url"`
	} `json:"websites"`
	Developed []game `json:"developed"`
	Published []game `json:"published"`
}

type involvedCompany struct {
	ID         int     `json:"id"`
	Developer  bool    `json:"developer"`
	Publisher  bool    `json:"publisher"`
	Porting    bool    `json:"porting"`
	Supporting bool    `json:"supporting"`
	Company    company `json:"company"`
}

type game struct {
	ID                int               `json:"id"`
	Name              string            `json:"name"`
	Summary           string            `json:"summary"`
	Rating            float64           `json:"rating"`
	FirstReleaseDate  int64             `json:"first_release_date"`
	Cover             *image            `json:"cover"`
	Artworks          []image           `json:"artworks"`
	Genres            []named           `json:"genres"`
	Collections       []named           `json:"collections"`
	SimilarGames      []game            `json:"similar_games"`
	InvolvedCompanies []involvedCompany `json:"involved_companies"`
	ReleaseDates      []releaseDate     `json:"release_dates"`
	Games             []game            `json:"games"`
	VersionParent     *int              `json:"version_parent"`
	GameType          int               `json:"game_type"`
	Localizations     []struct {
		Name   string `json:"name"`
		Region *struct {
			Identifier string `json:"identifier"`
		} `json:"region"`
	} `json:"game_localizations"`
	AlternativeNames []struct {
		Name    string `json:"name"`
		Comment string `json:"comment"`
	} `json:"alternative_names"`
}

// japaneseTitle prefers the Japanese release's name, then an alternative name
// that is evidently Japanese. Chinese names also use Han characters, so those
// without kana need IGDB to say they are Japanese.
func (g game) japaneseTitle() string {
	for _, l := range g.Localizations {
		if media.HasKana(l.Name) || (l.Region != nil && l.Region.Identifier == "ja-JP" && media.HasCJK(l.Name)) {
			return l.Name
		}
	}
	for _, a := range g.AlternativeNames {
		if media.HasKana(a.Name) || (strings.HasPrefix(strings.ToLower(a.Comment), "japanese") && media.HasCJK(a.Name)) {
			return a.Name
		}
	}
	return ""
}

type timeToBeat struct {
	Hastily    int `json:"hastily"`
	Normally   int `json:"normally"`
	Completely int `json:"completely"`
}

// accessToken returns a cached Twitch app access token, fetching a new one when
// the cached token is missing or about to expire.
func (p *Provider) accessToken(ctx context.Context) (string, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.token != "" && time.Now().Before(p.expireAt) {
		return p.token, nil
	}
	var resp struct {
		AccessToken string `json:"access_token"`
		ExpiresIn   int    `json:"expires_in"`
	}
	q := url.Values{
		"client_id":     {p.clientID},
		"client_secret": {p.clientSecret},
		"grant_type":    {"client_credentials"},
	}
	if err := common.Do(ctx, "POST", authURL+"?"+q.Encode(), nil, nil, &resp); err != nil {
		return "", fmt.Errorf("igdb: token: %w", err)
	}
	if resp.AccessToken == "" {
		return "", fmt.Errorf("igdb: token: empty access token")
	}
	ttl := time.Duration(resp.ExpiresIn) * time.Second
	if ttl > time.Minute {
		ttl -= time.Minute // renew a little before the real expiry
	}
	p.token, p.expireAt = resp.AccessToken, time.Now().Add(ttl)
	return p.token, nil
}

// post sends an Apicalypse query to an IGDB endpoint and decodes the result.
func (p *Provider) post(ctx context.Context, path, body string, out any) error {
	token, err := p.accessToken(ctx)
	if err != nil {
		return err
	}
	headers := map[string]string{
		"Authorization": "Bearer " + token,
		"Client-ID":     p.clientID,
		"Content-Type":  "text/plain",
	}
	err = common.Do(ctx, "POST", endpoint+"/"+path, headers, body, out)
	if common.IsStatus(err, 401) {
		// token revoked or expired early: fetch a new one and try once more
		p.mu.Lock()
		if p.token == token {
			p.token = ""
		}
		p.mu.Unlock()
		if token, err = p.accessToken(ctx); err != nil {
			return err
		}
		headers["Authorization"] = "Bearer " + token
		err = common.Do(ctx, "POST", endpoint+"/"+path, headers, body, out)
	}
	return err
}

func (p *Provider) Search(ctx context.Context, lot media.Lot, query string, page int) (media.SearchResults, error) {
	var out media.SearchResults
	if page < 1 {
		page = 1
	}
	q := quote(strings.TrimSpace(query))
	body := fmt.Sprintf(`fields id,name,cover.image_id,first_release_date,game_localizations.name,game_localizations.region.identifier,alternative_names.name,alternative_names.comment;
where version_parent = null;
search "%s";
limit %d;
offset %d;`, q, pageSize, (page-1)*pageSize)
	if !isASCII(q) {
		// IGDB's full-text search only covers the main (usually English) name;
		// Japanese and other titles live in alternative names and localizations.
		body = fmt.Sprintf(`fields id,name,cover.image_id,first_release_date,game_localizations.name,game_localizations.region.identifier,alternative_names.name,alternative_names.comment;
where version_parent = null & (name ~ *"%[1]s"* | alternative_names.name ~ *"%[1]s"* | game_localizations.name ~ *"%[1]s"*);
sort total_rating_count desc;
limit %[2]d;
offset %[3]d;`, q, pageSize, (page-1)*pageSize)
	}
	var games []game
	if err := p.post(ctx, "games", body, &games); err != nil {
		return out, err
	}
	for _, g := range games {
		out.Items = append(out.Items, media.SearchItem{
			Lot:         lot,
			Source:      media.IGDB,
			Identifier:  strconv.Itoa(g.ID),
			Title:       g.Name,
			TitleJa:     g.japaneseTitle(),
			Image:       p.imageURL(g.Cover),
			PublishYear: year(g.FirstReleaseDate),
		})
	}
	// IGDB reports the total in an x-count header, which the shared client
	// does not expose; count what was seen so far instead.
	out.Total = (page-1)*pageSize + len(games)
	out.HasNext = len(games) == pageSize
	return out, nil
}

const gameFields = `fields
    game_localizations.name,
    game_localizations.region.identifier,
    alternative_names.name,
    alternative_names.comment,
    similar_games.game_localizations.name,
    similar_games.game_localizations.region.identifier,
    similar_games.alternative_names.name,
    similar_games.alternative_names.comment,
    id,
    name,
    summary,
    rating,
    first_release_date,
    cover.image_id,
    artworks.image_id,
    genres.id,
    genres.name,
    collections.id,
    collections.name,
    similar_games.id,
    similar_games.name,
    similar_games.cover.image_id,
    involved_companies.id,
    involved_companies.developer,
    involved_companies.publisher,
    involved_companies.porting,
    involved_companies.supporting,
    involved_companies.company.id,
    involved_companies.company.name,
    release_dates.date,
    release_dates.platform.id,
    release_dates.platform.name;`

func (p *Provider) Details(ctx context.Context, lot media.Lot, identifier string) (media.Details, error) {
	var d media.Details
	id, err := strconv.Atoi(identifier)
	if err != nil {
		return d, media.ErrNotFound
	}
	var games []game
	body := fmt.Sprintf("%s\nwhere id = %d;", gameFields, id)
	if err := p.post(ctx, "games", body, &games); err != nil {
		return d, err
	}
	if len(games) == 0 {
		return d, media.ErrNotFound
	}
	g := games[0]
	ttb, _ := p.timeToBeat(ctx, id) // optional; IGDB has it for few games
	d = media.Details{
		Lot:            lot,
		Source:         media.IGDB,
		Identifier:     identifier,
		Title:          g.Name,
		TitleJa:        g.japaneseTitle(),
		Description:    common.StripHTML(g.Summary),
		PublishYear:    year(g.FirstReleaseDate),
		PublishDate:    unixDate(g.FirstReleaseDate),
		ProviderRating: g.Rating,
		SourceURL:      "https://www.igdb.com/games/" + slug(g.Name),
	}
	if c := p.imageURL(g.Cover); c != "" {
		d.Images = append(d.Images, c)
	}
	for _, a := range g.Artworks {
		if u := p.imageURL(&a); u != "" {
			d.Images = append(d.Images, u)
		}
	}
	seenGenres := map[string]bool{}
	for _, gn := range g.Genres {
		if gn.Name != "" && !seenGenres[gn.Name] {
			seenGenres[gn.Name] = true
			d.Genres = append(d.Genres, gn.Name)
		}
	}
	for _, c := range g.Collections {
		d.Groups = append(d.Groups, media.GroupRef{
			Source:     media.IGDB,
			Identifier: strconv.Itoa(c.ID),
			Title:      c.Name,
		})
	}
	seenPeople := map[string]bool{}
	for _, ic := range g.InvolvedCompanies {
		key := strconv.Itoa(ic.Company.ID)
		if ic.Company.Name == "" || seenPeople[key] {
			continue
		}
		seenPeople[key] = true
		d.People = append(d.People, media.PersonRef{
			Source:     media.IGDB,
			Identifier: "company:" + key,
			Name:       ic.Company.Name,
			Role:       role(ic),
		})
	}
	for _, sg := range g.SimilarGames {
		if sg.Name == "" {
			continue
		}
		d.Suggestions = append(d.Suggestions, media.SearchItem{
			Lot:         media.VideoGame,
			Source:      media.IGDB,
			Identifier:  strconv.Itoa(sg.ID),
			Title:       sg.Name,
			TitleJa:     sg.japaneseTitle(),
			Image:       p.imageURL(sg.Cover),
			PublishYear: year(sg.FirstReleaseDate),
		})
	}
	d.Specifics.Platforms = platforms(g.ReleaseDates)
	if ttb != nil {
		d.Specifics.TimeToBeat = ttb
	}
	return d, nil
}

// timeToBeat returns the community times in minutes, or nil when unknown.
func (p *Provider) timeToBeat(ctx context.Context, gameID int) (*media.TimeToBeat, error) {
	var resp []timeToBeat
	body := fmt.Sprintf("fields hastily,normally,completely;\nwhere game_id = %d;", gameID)
	if err := p.post(ctx, "game_time_to_beats", body, &resp); err != nil {
		return nil, err
	}
	if len(resp) == 0 {
		return nil, nil
	}
	t := resp[0]
	ttb := media.TimeToBeat{
		Hastily:    secondsToMinutes(t.Hastily),
		Normally:   secondsToMinutes(t.Normally),
		Completely: secondsToMinutes(t.Completely),
	}
	if ttb == (media.TimeToBeat{}) {
		return nil, nil
	}
	return &ttb, nil
}

const collectionFields = `fields
    id,
    name,
    games.id,
    games.name,
    games.cover.image_id,
    games.version_parent;`

func (p *Provider) GroupDetails(ctx context.Context, lot media.Lot, identifier string) (media.GroupDetails, error) {
	var out media.GroupDetails
	id, err := strconv.Atoi(identifier)
	if err != nil {
		return out, media.ErrNotFound
	}
	var cols []game
	body := fmt.Sprintf("%s\nwhere id = %d;", collectionFields, id)
	if err := p.post(ctx, "collections", body, &cols); err != nil {
		return out, err
	}
	if len(cols) == 0 {
		return out, media.ErrNotFound
	}
	c := cols[0]
	out = media.GroupDetails{
		Lot:        media.VideoGame,
		Source:     media.IGDB,
		Identifier: strconv.Itoa(c.ID),
		Title:      c.Name,
		SourceURL:  "https://www.igdb.com/collection/" + slug(c.Name),
	}
	for _, g := range c.Games {
		if g.VersionParent != nil || g.Name == "" {
			continue
		}
		out.Items = append(out.Items, media.SearchItem{
			Lot:        media.VideoGame,
			Source:     media.IGDB,
			Identifier: strconv.Itoa(g.ID),
			Title:      g.Name,
			Image:      p.imageURL(g.Cover),
		})
	}
	return out, nil
}

const companyFields = `fields
    id,
    name,
    description,
    logo.image_id,
    websites.url,
    developed.id,
    developed.name,
    developed.cover.image_id,
    developed.first_release_date,
    developed.game_type,
    developed.version_parent,
    published.id,
    published.name,
    published.cover.image_id,
    published.first_release_date,
    published.game_type,
    published.version_parent;`

// ownGames are the types of games that are news: not extras, bundles, ports,
// mods, seasons or updates.
var ownGames = map[int]bool{0: true, 4: true, 8: true, 9: true, 10: true} // main, standalone expansion, remake, remaster, expanded

// TellsNewWorks: IGDB lists the games of a company before they are out.
func (p *Provider) TellsNewWorks() bool { return true }

func (p *Provider) PersonDetails(ctx context.Context, identifier string) (media.PersonDetails, error) {
	var out media.PersonDetails
	kind, idStr, ok := strings.Cut(identifier, ":")
	if !ok {
		kind, idStr = "company", identifier
	}
	if kind != "company" {
		return out, media.ErrNotFound
	}
	if _, err := strconv.Atoi(idStr); err != nil {
		return out, media.ErrNotFound
	}
	var cs []company
	body := fmt.Sprintf("%s\nwhere id = %s;", companyFields, idStr)
	if err := p.post(ctx, "companies", body, &cs); err != nil {
		return out, err
	}
	if len(cs) == 0 {
		return out, media.ErrNotFound
	}
	c := cs[0]
	out = media.PersonDetails{
		Source:      media.IGDB,
		Identifier:  identifier,
		Name:        c.Name,
		Description: common.StripHTML(c.Description),
		SourceURL:   "https://www.igdb.com/companies/" + slug(c.Name),
	}
	if u := p.imageURL(c.Logo); u != "" {
		out.Images = []string{u}
	}
	if len(c.Websites) > 0 {
		out.Website = c.Websites[0].URL
	}
	seen := map[string]bool{}
	addWorks := func(games []game, credit string) {
		for _, g := range games {
			if g.Name == "" || seen[strconv.Itoa(g.ID)] {
				continue
			}
			seen[strconv.Itoa(g.ID)] = true
			w := media.PersonWork{
				Item: media.SearchItem{
					Lot:         media.VideoGame,
					Source:      media.IGDB,
					Identifier:  strconv.Itoa(g.ID),
					Title:       g.Name,
					Image:       p.imageURL(g.Cover),
					PublishYear: year(g.FirstReleaseDate),
				},
				Role:  credit,
				Minor: g.VersionParent != nil || !ownGames[g.GameType],
			}
			if g.FirstReleaseDate != 0 {
				day := time.Unix(g.FirstReleaseDate, 0).UTC()
				w.Release, w.Upcoming = day.Format("2006-01-02"), day.After(time.Now())
				if w.Upcoming && day.Month() == time.December && day.Day() == 31 {
					w.Release = day.Format("2006") // how IGDB writes "some time in that year"
				}
			}
			out.Works = append(out.Works, w)
		}
	}
	addWorks(c.Published, "Publishing")
	addWorks(c.Developed, "Development")
	return out, nil
}

func (p *Provider) imageURL(i *image) string {
	if i == nil || i.ImageID == "" {
		return ""
	}
	return imageBase + "/" + i.ImageID + ".jpg"
}

// role picks the first credit the involved company has, like Ryot.
func role(ic involvedCompany) string {
	switch {
	case ic.Developer:
		return "Development"
	case ic.Publisher:
		return "Publishing"
	case ic.Porting:
		return "Porting"
	case ic.Supporting:
		return "Supporting"
	}
	return "Unknown"
}

func platforms(dates []releaseDate) []string {
	var out []string
	seen := map[string]bool{}
	for _, rd := range dates {
		if rd.Platform == nil || rd.Platform.Name == "" || seen[rd.Platform.Name] {
			continue
		}
		seen[rd.Platform.Name] = true
		out = append(out, rd.Platform.Name)
	}
	sort.Strings(out)
	return out
}

func isASCII(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] >= 0x80 {
			return false
		}
	}
	return true
}

// quote escapes a search term for an Apicalypse string literal.
func quote(s string) string {
	return strings.NewReplacer(`\`, `\\`, `"`, `\"`).Replace(s)
}

// slug makes the path part of an igdb.com URL from a name.
func slug(s string) string {
	var b strings.Builder
	dash := false
	for _, r := range strings.ToLower(s) {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			b.WriteRune(r)
			dash = false
			continue
		}
		if !dash && b.Len() > 0 {
			b.WriteByte('-')
			dash = true
		}
	}
	return strings.TrimSuffix(b.String(), "-")
}

func unixDate(sec int64) string {
	if sec <= 0 {
		return ""
	}
	t := time.Unix(sec, 0).UTC()
	return common.Date(t.Year(), int(t.Month()), t.Day())
}

func year(sec int64) int {
	return common.Year(unixDate(sec))
}

func secondsToMinutes(sec int) int {
	if sec <= 0 {
		return 0
	}
	return (sec + 30) / 60
}
