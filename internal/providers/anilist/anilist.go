// Package anilist provides anime and manga from AniList (no key needed).
package anilist

import (
	"context"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/rurutheGeek/ikki/internal/media"
	"github.com/rurutheGeek/ikki/internal/providers/common"
)

const endpoint = "https://graphql.anilist.co"

type Provider struct {
	// PreferJapanese shows native titles when true. English/romaji otherwise.
	PreferredTitle string // romaji | english | native
}

func New(preferredTitle string) *Provider { return &Provider{PreferredTitle: preferredTitle} }

func (p *Provider) Source() media.Source { return media.AniList }
func (p *Provider) Lots() []media.Lot    { return []media.Lot{media.Anime, media.Manga} }

func mediaType(l media.Lot) string {
	if l == media.Manga {
		return "MANGA"
	}
	return "ANIME"
}

type title struct {
	Romaji  string `json:"romaji"`
	English string `json:"english"`
	Native  string `json:"native"`
}

// japanese is the native title of a work from Japan.
func japanese(t title, country string) string {
	if country == "JP" && media.HasCJK(t.Native) {
		return t.Native
	}
	return ""
}

func (p *Provider) pick(t title) string {
	var order []string
	switch p.PreferredTitle {
	case "native":
		order = []string{t.Native, t.Romaji, t.English}
	case "english":
		order = []string{t.English, t.Romaji, t.Native}
	default:
		order = []string{t.Romaji, t.English, t.Native}
	}
	for _, s := range order {
		if s != "" {
			return s
		}
	}
	return ""
}

type fuzzyDate struct{ Year, Month, Day int }

type gqlResp[T any] struct {
	Data   T `json:"data"`
	Errors []struct {
		Message string `json:"message"`
		Status  int    `json:"status"`
	} `json:"errors"`
}

func query[T any](ctx context.Context, q string, vars map[string]any) (T, error) {
	var r gqlResp[T]
	err := common.Do(ctx, "POST", endpoint, nil, map[string]any{"query": q, "variables": vars}, &r)
	if err != nil {
		return r.Data, err
	}
	if len(r.Errors) > 0 {
		if r.Errors[0].Status == 404 {
			return r.Data, media.ErrNotFound
		}
		return r.Data, fmt.Errorf("anilist: %s", r.Errors[0].Message)
	}
	return r.Data, nil
}

const searchQuery = `query($search: String, $type: MediaType, $page: Int, $perPage: Int) {
  Page(page: $page, perPage: $perPage) {
    pageInfo { total hasNextPage }
    media(search: $search, type: $type, sort: SEARCH_MATCH) {
      id title { romaji english native } countryOfOrigin coverImage { large } startDate { year }
    }
  }
}`

func (p *Provider) Search(ctx context.Context, lot media.Lot, q string, page int) (media.SearchResults, error) {
	var out media.SearchResults
	data, err := query[struct {
		Page struct {
			PageInfo struct {
				Total       int  `json:"total"`
				HasNextPage bool `json:"hasNextPage"`
			} `json:"pageInfo"`
			Media []struct {
				ID              int                    `json:"id"`
				Title           title                  `json:"title"`
				CountryOfOrigin string                 `json:"countryOfOrigin"`
				CoverImage      struct{ Large string } `json:"coverImage"`
				StartDate       fuzzyDate              `json:"startDate"`
			} `json:"media"`
		} `json:"Page"`
	}](ctx, searchQuery, map[string]any{"search": q, "type": mediaType(lot), "page": page, "perPage": 20})
	if err != nil {
		return out, err
	}
	for _, m := range data.Page.Media {
		out.Items = append(out.Items, media.SearchItem{Lot: lot, Source: media.AniList, Identifier: strconv.Itoa(m.ID),
			Title: p.pick(m.Title), TitleJa: japanese(m.Title, m.CountryOfOrigin), Image: m.CoverImage.Large, PublishYear: m.StartDate.Year})
	}
	out.Total = data.Page.PageInfo.Total
	out.HasNext = data.Page.PageInfo.HasNextPage
	return out, nil
}

const detailsQuery = `query($id: Int, $type: MediaType) {
  Media(id: $id, type: $type) {
    id format title { romaji english native } description(asHtml: false) status isAdult countryOfOrigin
    coverImage { extraLarge } bannerImage startDate { year month day } averageScore
    episodes duration chapters volumes genres siteUrl idMal
    tags { name rank isMediaSpoiler }
    studios { edges { isMain node { id name } } }
    staff(perPage: 15, sort: [RELEVANCE]) { edges { role node { id name { full native } image { medium } } } }
    characters(perPage: 15, sort: [ROLE, RELEVANCE]) { edges { role node { name { full } } voiceActors(language: JAPANESE) { id name { full native } image { medium } } } }
    airingSchedule(notYetAired: true, perPage: 50) { nodes { episode airingAt } }
    recommendations(perPage: 12, sort: [RATING_DESC]) { nodes { mediaRecommendation { id type countryOfOrigin title { romaji english native } coverImage { large } startDate { year } } } }
  }
}`

type staffNode struct {
	ID    int                           `json:"id"`
	Name  struct{ Full, Native string } `json:"name"`
	Image struct{ Medium string }       `json:"image"`
}

func (p *Provider) Details(ctx context.Context, lot media.Lot, identifier string) (media.Details, error) {
	var d media.Details
	id, err := strconv.Atoi(identifier)
	if err != nil {
		return d, media.ErrNotFound
	}
	data, err := query[struct {
		Media struct {
			ID              int                         `json:"id"`
			Format          string                      `json:"format"`
			Title           title                       `json:"title"`
			Description     string                      `json:"description"`
			Status          string                      `json:"status"`
			IsAdult         bool                        `json:"isAdult"`
			CountryOfOrigin string                      `json:"countryOfOrigin"`
			CoverImage      struct{ ExtraLarge string } `json:"coverImage"`
			BannerImage     string                      `json:"bannerImage"`
			StartDate       fuzzyDate                   `json:"startDate"`
			AverageScore    int                         `json:"averageScore"`
			Episodes        int                         `json:"episodes"`
			Duration        int                         `json:"duration"`
			Chapters        int                         `json:"chapters"`
			Volumes         int                         `json:"volumes"`
			Genres          []string                    `json:"genres"`
			SiteURL         string                      `json:"siteUrl"`
			IDMal           int                         `json:"idMal"`
			Tags            []struct {
				Name           string `json:"name"`
				Rank           int    `json:"rank"`
				IsMediaSpoiler bool   `json:"isMediaSpoiler"`
			} `json:"tags"`
			Studios struct {
				Edges []struct {
					IsMain bool `json:"isMain"`
					Node   struct {
						ID   int    `json:"id"`
						Name string `json:"name"`
					} `json:"node"`
				} `json:"edges"`
			} `json:"studios"`
			Staff struct {
				Edges []struct {
					Role string    `json:"role"`
					Node staffNode `json:"node"`
				} `json:"edges"`
			} `json:"staff"`
			Characters struct {
				Edges []struct {
					Role        string                               `json:"role"`
					Node        struct{ Name struct{ Full string } } `json:"node"`
					VoiceActors []staffNode                          `json:"voiceActors"`
				} `json:"edges"`
			} `json:"characters"`
			AiringSchedule struct {
				Nodes []struct {
					Episode  int   `json:"episode"`
					AiringAt int64 `json:"airingAt"`
				} `json:"nodes"`
			} `json:"airingSchedule"`
			Recommendations struct {
				Nodes []struct {
					MediaRecommendation *struct {
						ID              int                    `json:"id"`
						Type            string                 `json:"type"`
						Title           title                  `json:"title"`
						CountryOfOrigin string                 `json:"countryOfOrigin"`
						CoverImage      struct{ Large string } `json:"coverImage"`
						StartDate       fuzzyDate              `json:"startDate"`
					} `json:"mediaRecommendation"`
				} `json:"nodes"`
			} `json:"recommendations"`
		} `json:"Media"`
	}](ctx, detailsQuery, map[string]any{"id": id, "type": mediaType(lot)})
	if err != nil {
		return d, err
	}
	m := data.Media
	d = media.Details{Lot: lot, Source: media.AniList, Identifier: identifier, Title: p.pick(m.Title),
		TitleJa:     japanese(m.Title, m.CountryOfOrigin),
		Description: common.StripHTML(m.Description), PublishYear: m.StartDate.Year,
		PublishDate:      common.Date(m.StartDate.Year, m.StartDate.Month, m.StartDate.Day),
		ProductionStatus: strings.ToLower(m.Status), ProviderRating: float64(m.AverageScore), IsNSFW: m.IsAdult,
		SourceURL: m.SiteURL, Genres: m.Genres, ExternalIDs: map[string]string{}, Novel: m.Format == "NOVEL"}
	if m.Title.Native != "" && m.Title.Native != d.Title {
		d.OriginalTitle = m.Title.Native
	}
	switch m.CountryOfOrigin {
	case "JP":
		d.OriginalLanguage = "ja"
	case "KR":
		d.OriginalLanguage = "ko"
	case "CN", "TW":
		d.OriginalLanguage = "zh"
	}
	if m.IDMal > 0 {
		d.ExternalIDs["myanimelist"] = strconv.Itoa(m.IDMal)
	}
	if m.CoverImage.ExtraLarge != "" {
		d.Images = append(d.Images, m.CoverImage.ExtraLarge)
	}
	if m.BannerImage != "" {
		d.Images = append(d.Images, m.BannerImage)
	}
	for _, t := range m.Tags {
		if !t.IsMediaSpoiler && t.Rank >= 70 {
			d.Genres = append(d.Genres, t.Name)
		}
	}
	for _, e := range m.Studios.Edges {
		role := "Production"
		if e.IsMain {
			role = "Studio"
		}
		d.People = append(d.People, media.PersonRef{Source: media.AniList, Identifier: "studio:" + strconv.Itoa(e.Node.ID), Name: e.Node.Name, Role: role})
	}
	for _, e := range m.Staff.Edges {
		d.People = append(d.People, media.PersonRef{Source: media.AniList, Identifier: "staff:" + strconv.Itoa(e.Node.ID),
			Name: staffName(e.Node), Role: e.Role, Image: e.Node.Image.Medium})
	}
	for _, e := range m.Characters.Edges {
		for _, va := range e.VoiceActors {
			d.People = append(d.People, media.PersonRef{Source: media.AniList, Identifier: "staff:" + strconv.Itoa(va.ID),
				Name: staffName(va), Role: "Voice Actor", Character: e.Node.Name.Full, Image: va.Image.Medium})
		}
	}
	sp := &d.Specifics
	if lot == media.Anime {
		sp.Episodes = m.Episodes
		if m.Episodes > 0 && m.Duration > 0 {
			sp.Runtime = m.Episodes * m.Duration
		}
		for _, n := range m.AiringSchedule.Nodes {
			sp.AiringSchedule = append(sp.AiringSchedule, media.AiringEpisode{Episode: n.Episode,
				AiringAt: time.Unix(n.AiringAt, 0).UTC().Format(time.RFC3339)})
		}
	} else {
		sp.Chapters = float64(m.Chapters)
		sp.Volumes = m.Volumes
	}
	for _, n := range m.Recommendations.Nodes {
		r := n.MediaRecommendation
		if r == nil {
			continue
		}
		l := media.Anime
		if r.Type == "MANGA" {
			l = media.Manga
		}
		d.Suggestions = append(d.Suggestions, media.SearchItem{Lot: l, Source: media.AniList, Identifier: strconv.Itoa(r.ID),
			Title: p.pick(r.Title), TitleJa: japanese(r.Title, r.CountryOfOrigin), Image: r.CoverImage.Large, PublishYear: r.StartDate.Year})
	}
	return d, nil
}

func (p *Provider) staffPreferred(n staffNode) string { return staffName(n) }

func staffName(n staffNode) string {
	if n.Name.Full != "" {
		return n.Name.Full
	}
	return n.Name.Native
}

const staffQuery = `query($id: Int) {
  Staff(id: $id) {
    id name { full native } description image { large } gender dateOfBirth { year month day } dateOfDeath { year month day }
    homeTown siteUrl
    staffMedia(perPage: 50, sort: [START_DATE_DESC]) { edges { staffRole node { id type title { romaji english native } coverImage { large } startDate { year month day } status countryOfOrigin } } }
    characterMedia: characterMedia(perPage: 50, sort: [START_DATE_DESC]) { edges { characters { name { full } } node { id type title { romaji english native } coverImage { large } startDate { year month day } status countryOfOrigin } } }
  }
}`

const studioQuery = `query($id: Int) {
  Studio(id: $id) {
    id name siteUrl
    media(perPage: 50, sort: [START_DATE_DESC]) { nodes { id type title { romaji english native } coverImage { large } startDate { year month day } status countryOfOrigin } }
  }
}`

type workNode struct {
	ID              int                    `json:"id"`
	Type            string                 `json:"type"`
	Title           title                  `json:"title"`
	CountryOfOrigin string                 `json:"countryOfOrigin"`
	CoverImage      struct{ Large string } `json:"coverImage"`
	StartDate       fuzzyDate              `json:"startDate"`
	Status          string                 `json:"status"`
}

// smallParts are roles that are not news to somebody who follows a person: help
// with one episode, and work on an edition.
var smallParts = regexp.MustCompile(`(?i)\(eps?\b|^(assistant|translator|translation|lettering|touch-up|editing|editor|endcard|key animation|2nd key animation|in-between|illustration cooperation|special thanks)`)

// work is a work of a person or a studio in some role.
func (p *Provider) work(n workNode, role, character string) media.PersonWork {
	release := ""
	if d := n.StartDate; d.Year > 0 {
		release = fmt.Sprintf("%04d", d.Year)
		if d.Month > 0 {
			release += fmt.Sprintf("-%02d", d.Month)
			if d.Day > 0 {
				release += fmt.Sprintf("-%02d", d.Day)
			}
		}
	}
	return media.PersonWork{Item: p.item(n), Role: role, Character: character, Release: release,
		Upcoming: n.Status == "NOT_YET_RELEASED", Minor: smallParts.MatchString(role)}
}

// TellsNewWorks: AniList lists the works of a person or a studio once they are announced.
func (p *Provider) TellsNewWorks() bool { return true }

func (p *Provider) item(n workNode) media.SearchItem {
	l := media.Anime
	if n.Type == "MANGA" {
		l = media.Manga
	}
	return media.SearchItem{Lot: l, Source: media.AniList, Identifier: strconv.Itoa(n.ID), Title: p.pick(n.Title),
		TitleJa: japanese(n.Title, n.CountryOfOrigin), Image: n.CoverImage.Large, PublishYear: n.StartDate.Year}
}

func (p *Provider) PersonDetails(ctx context.Context, identifier string) (media.PersonDetails, error) {
	var out media.PersonDetails
	kind, idStr, ok := strings.Cut(identifier, ":")
	id, err := strconv.Atoi(idStr)
	if !ok || err != nil {
		return out, media.ErrNotFound
	}
	out.Source, out.Identifier = media.AniList, identifier
	if kind == "studio" {
		data, err := query[struct {
			Studio struct {
				Name    string                     `json:"name"`
				SiteURL string                     `json:"siteUrl"`
				Media   struct{ Nodes []workNode } `json:"media"`
			} `json:"Studio"`
		}](ctx, studioQuery, map[string]any{"id": id})
		if err != nil {
			return out, err
		}
		out.Name, out.SourceURL = data.Studio.Name, data.Studio.SiteURL
		for _, n := range data.Studio.Media.Nodes {
			out.Works = append(out.Works, p.work(n, "Studio", ""))
		}
		return out, nil
	}
	data, err := query[struct {
		Staff struct {
			Name        struct{ Full, Native string } `json:"name"`
			Description string                        `json:"description"`
			Image       struct{ Large string }        `json:"image"`
			Gender      string                        `json:"gender"`
			DateOfBirth fuzzyDate                     `json:"dateOfBirth"`
			DateOfDeath fuzzyDate                     `json:"dateOfDeath"`
			HomeTown    string                        `json:"homeTown"`
			SiteURL     string                        `json:"siteUrl"`
			StaffMedia  struct {
				Edges []struct {
					StaffRole string   `json:"staffRole"`
					Node      workNode `json:"node"`
				} `json:"edges"`
			} `json:"staffMedia"`
			CharacterMedia struct {
				Edges []struct {
					Characters []struct{ Name struct{ Full string } } `json:"characters"`
					Node       workNode                               `json:"node"`
				} `json:"edges"`
			} `json:"characterMedia"`
		} `json:"Staff"`
	}](ctx, staffQuery, map[string]any{"id": id})
	if err != nil {
		return out, err
	}
	st := data.Staff
	out.Name = st.Name.Full
	if out.Name == "" {
		out.Name = st.Name.Native
	}
	out.Description = common.StripHTML(st.Description)
	out.Gender = st.Gender
	out.BirthDate = common.Date(st.DateOfBirth.Year, st.DateOfBirth.Month, st.DateOfBirth.Day)
	out.DeathDate = common.Date(st.DateOfDeath.Year, st.DateOfDeath.Month, st.DateOfDeath.Day)
	out.Place = st.HomeTown
	out.SourceURL = st.SiteURL
	if st.Image.Large != "" {
		out.Images = []string{st.Image.Large}
	}
	for _, e := range st.StaffMedia.Edges {
		out.Works = append(out.Works, p.work(e.Node, e.StaffRole, ""))
	}
	for _, e := range st.CharacterMedia.Edges {
		ch := ""
		if len(e.Characters) > 0 {
			ch = e.Characters[0].Name.Full
		}
		out.Works = append(out.Works, p.work(e.Node, "Voice Actor", ch))
	}
	return out, nil
}
