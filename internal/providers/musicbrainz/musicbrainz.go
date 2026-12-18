// Package musicbrainz provides music recordings from MusicBrainz (no key needed).
// MusicBrainz asks clients to send at most one request per second; all requests
// go through a mutex-guarded last-request time.
package musicbrainz

import (
	"context"
	"fmt"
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
	baseURL   = "https://musicbrainz.org"
	apiURL    = baseURL + "/ws/2"
	coverURL  = "https://coverartarchive.org"
	pageSize  = 20
	minPeriod = time.Second
)

type Provider struct {
	mu   sync.Mutex
	last time.Time
}

func New() *Provider { return &Provider{} }

func (p *Provider) Source() media.Source { return media.MusicBrainz }
func (p *Provider) Lots() []media.Lot    { return []media.Lot{media.Music} }

// get waits for the one-request-per-second limit and decodes JSON into out.
// MusicBrainz occasionally answers 503 when busy; retry those a few times.
func (p *Provider) get(ctx context.Context, u string, out any) error {
	var err error
	for attempt := 0; attempt < 4; attempt++ {
		if werr := p.wait(ctx); werr != nil {
			return werr
		}
		err = common.GetJSON(ctx, u, nil, out)
		if err == nil {
			return nil
		}
		msg := err.Error()
		if !strings.Contains(msg, " 503 ") && !strings.Contains(msg, " 429 ") {
			return err
		}
		if attempt < 3 {
			if serr := sleepCtx(ctx, time.Duration(attempt+1)*time.Second); serr != nil {
				return serr
			}
		}
	}
	return err
}

func sleepCtx(ctx context.Context, d time.Duration) error {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}

// wait blocks until at least one second has passed since the previous request.
func (p *Provider) wait(ctx context.Context) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return err
	}
	if !p.last.IsZero() {
		if d := time.Until(p.last.Add(minPeriod)); d > 0 {
			t := time.NewTimer(d)
			select {
			case <-ctx.Done():
				t.Stop()
				return ctx.Err()
			case <-t.C:
			}
		}
	}
	p.last = time.Now()
	return nil
}

type artistCredit struct {
	Name   string `json:"name"`
	Artist struct {
		ID   string `json:"id"`
		Name string `json:"name"`
	} `json:"artist"`
}

type releaseGroup struct {
	ID               string         `json:"id"`
	Title            string         `json:"title"`
	PrimaryType      string         `json:"primary-type"`
	SecondaryTypes   []string       `json:"secondary-types"`
	Disambiguation   string         `json:"disambiguation"`
	FirstReleaseDate string         `json:"first-release-date"`
	ArtistCredit     []artistCredit `json:"artist-credit"`
}

type release struct {
	ID           string        `json:"id"`
	Title        string        `json:"title"`
	Status       string        `json:"status"`
	Date         string        `json:"date"`
	ReleaseGroup *releaseGroup `json:"release-group"`
}

type recording struct {
	ID               string         `json:"id"`
	Title            string         `json:"title"`
	Length           int64          `json:"length"`
	FirstReleaseDate string         `json:"first-release-date"`
	Disambiguation   string         `json:"disambiguation"`
	ArtistCredit     []artistCredit `json:"artist-credit"`
	Releases         []release      `json:"releases"`
	ISRCs            []string       `json:"isrcs"`
}

type recordingSearchResponse struct {
	Count      int         `json:"count"`
	Recordings []recording `json:"recordings"`
}

func (p *Provider) Search(ctx context.Context, lot media.Lot, query string, page int) (media.SearchResults, error) {
	var out media.SearchResults
	if page < 1 {
		page = 1
	}
	params := url.Values{
		"query":  {buildQuery(query, []string{"recording", "artist"})},
		"fmt":    {"json"},
		"limit":  {strconv.Itoa(pageSize)},
		"offset": {strconv.Itoa((page - 1) * pageSize)},
	}
	var resp recordingSearchResponse
	if err := p.get(ctx, apiURL+"/recording?"+params.Encode(), &resp); err != nil {
		return out, err
	}
	for _, r := range resp.Recordings {
		_, year := extractDate(r.FirstReleaseDate)
		out.Items = append(out.Items, media.SearchItem{
			Lot:         lot,
			Source:      media.MusicBrainz,
			Identifier:  r.ID,
			Title:       r.Title,
			PublishYear: year,
		})
	}
	out.Total = resp.Count
	out.HasNext = page*pageSize < resp.Count
	return out, nil
}

func buildQuery(query string, fields []string) string {
	parts := make([]string, 0, len(fields))
	for _, field := range fields {
		parts = append(parts, fmt.Sprintf("%s:(%s)", field, query))
	}
	return strings.Join(parts, " OR ")
}

func extractDate(raw string) (string, int) {
	raw = strings.TrimSpace(raw)
	year := common.Year(raw)
	date := ""
	if len(raw) == 10 && !strings.Contains(raw, "?") && raw[4] == '-' && raw[7] == '-' {
		y, err1 := strconv.Atoi(raw[:4])
		m, err2 := strconv.Atoi(raw[5:7])
		d, err3 := strconv.Atoi(raw[8:10])
		if err1 == nil && err2 == nil && err3 == nil {
			if _, err := time.Parse("2006-01-02", raw); err == nil {
				date = common.Date(y, m, d)
			}
		}
	}
	return date, year
}

func (p *Provider) Details(ctx context.Context, lot media.Lot, identifier string) (media.Details, error) {
	var d media.Details
	id := strings.TrimSpace(identifier)
	if id == "" {
		return d, media.ErrNotFound
	}
	params := url.Values{
		"inc": {"artist-credits releases isrcs release-groups"},
		"fmt": {"json"},
	}
	var rec recording
	if err := p.get(ctx, apiURL+"/recording/"+url.PathEscape(id)+"?"+params.Encode(), &rec); err != nil {
		return d, err
	}
	if rec.ID == "" && rec.Title == "" {
		return d, media.ErrNotFound
	}
	date, year := extractDate(rec.FirstReleaseDate)
	d = media.Details{
		Lot:         lot,
		Source:      media.MusicBrainz,
		Identifier:  id,
		Title:       rec.Title,
		PublishYear: year,
		PublishDate: date,
		SourceURL:   baseURL + "/recording/" + url.PathEscape(id),
	}
	if len(rec.ISRCs) > 0 {
		d.ExternalIDs = map[string]string{"isrc": rec.ISRCs[0]}
	}
	byVarious := len(rec.ArtistCredit) > 1
	for _, credit := range rec.ArtistCredit {
		name := credit.Name
		if name == "" {
			name = credit.Artist.Name
		}
		if name == "" {
			continue
		}
		if credit.Artist.ID != "" {
			d.People = append(d.People, media.PersonRef{
				Source:     media.MusicBrainz,
				Identifier: credit.Artist.ID,
				Name:       name,
				Role:       "Artist",
			})
		} else {
			d.FreeCreators = append(d.FreeCreators, media.FreeCreator{Name: name, Role: "Artist"})
		}
	}
	seenGroups := map[string]bool{}
	var firstGroup *releaseGroup
	for _, rel := range rec.Releases {
		rg := rel.ReleaseGroup
		if rg == nil || rg.ID == "" || seenGroups[rg.ID] {
			continue
		}
		seenGroups[rg.ID] = true
		if firstGroup == nil {
			firstGroup = rg
		}
		d.Groups = append(d.Groups, media.GroupRef{
			Source:     media.MusicBrainz,
			Identifier: rg.ID,
			Title:      rg.Title,
		})
	}
	cover := ""
	if firstGroup != nil {
		cover = p.coverFor(ctx, "release-group", firstGroup.ID)
	}
	if cover == "" {
		for _, rel := range rec.Releases {
			if rel.ID == "" {
				continue
			}
			if cover = p.coverFor(ctx, "release", rel.ID); cover != "" {
				break
			}
		}
	}
	if cover != "" {
		d.Images = append(d.Images, cover)
	}
	d.Specifics.ByVariousArtists = byVarious
	d.Specifics.Runtime = minutesFromMillis(rec.Length)
	if firstGroup != nil {
		d.Specifics.Album = firstGroup.Title
	}
	return d, nil
}

func minutesFromMillis(ms int64) int {
	if ms <= 0 {
		return 0
	}
	return int((ms + 30000) / 60000)
}

type coverArtResponse struct {
	Images []struct {
		Front      bool              `json:"front"`
		Image      string            `json:"image"`
		Thumbnails map[string]string `json:"thumbnails"`
	} `json:"images"`
}

func (p *Provider) coverFor(ctx context.Context, kind, id string) string {
	if id == "" {
		return ""
	}
	var resp coverArtResponse
	if err := p.get(ctx, coverURL+"/"+kind+"/"+url.PathEscape(id), &resp); err != nil {
		return ""
	}
	if len(resp.Images) == 0 {
		return ""
	}
	img := resp.Images[0]
	for _, i := range resp.Images {
		if i.Front {
			img = i
			break
		}
	}
	for _, key := range []string{"1200", "500", "250", "large", "small"} {
		if u := img.Thumbnails[key]; u != "" {
			return u
		}
	}
	return img.Image
}

type releaseBrowseResponse struct {
	Releases []release `json:"releases"`
}

type releaseDetail struct {
	ID    string `json:"id"`
	Title string `json:"title"`
	Media []struct {
		Tracks []struct {
			Title     string `json:"title"`
			Recording *struct {
				ID    string `json:"id"`
				Title string `json:"title"`
			} `json:"recording"`
		} `json:"tracks"`
	} `json:"media"`
}

func (p *Provider) GroupDetails(ctx context.Context, lot media.Lot, identifier string) (media.GroupDetails, error) {
	var out media.GroupDetails
	id := strings.TrimSpace(identifier)
	if id == "" {
		return out, media.ErrNotFound
	}
	var rg releaseGroup
	params := url.Values{"inc": {"artist-credits"}, "fmt": {"json"}}
	if err := p.get(ctx, apiURL+"/release-group/"+url.PathEscape(id)+"?"+params.Encode(), &rg); err != nil {
		return out, err
	}
	if rg.ID == "" && rg.Title == "" {
		return out, media.ErrNotFound
	}
	_, year := extractDate(rg.FirstReleaseDate)
	out = media.GroupDetails{
		Lot:         media.Music,
		Source:      media.MusicBrainz,
		Identifier:  rg.ID,
		Title:       rg.Title,
		Description: releaseGroupDescription(rg),
		SourceURL:   baseURL + "/release-group/" + url.PathEscape(rg.ID),
	}
	var releases releaseBrowseResponse
	browseParams := url.Values{
		"release-group": {rg.ID},
		"fmt":           {"json"},
		"limit":         {"100"},
	}
	if err := p.get(ctx, apiURL+"/release?"+browseParams.Encode(), &releases); err != nil {
		return out, err
	}
	chosen := chooseRelease(releases.Releases)
	cover := ""
	if chosen != nil && chosen.ID != "" {
		cover = p.coverFor(ctx, "release", chosen.ID)
		rparams := url.Values{"inc": {"recordings artist-credits"}, "fmt": {"json"}}
		var rel releaseDetail
		if err := p.get(ctx, apiURL+"/release/"+url.PathEscape(chosen.ID)+"?"+rparams.Encode(), &rel); err != nil {
			return out, err
		}
		for _, medium := range rel.Media {
			for _, track := range medium.Tracks {
				if track.Recording == nil || track.Recording.ID == "" {
					continue
				}
				title := track.Title
				if title == "" {
					title = track.Recording.Title
				}
				out.Items = append(out.Items, media.SearchItem{
					Lot:         media.Music,
					Source:      media.MusicBrainz,
					Identifier:  track.Recording.ID,
					Title:       title,
					Image:       cover,
					PublishYear: year,
				})
			}
		}
	}
	if cover == "" {
		cover = p.coverFor(ctx, "release-group", rg.ID)
		// Fill in the image on any items built before the cover was found.
		if cover != "" {
			for i := range out.Items {
				out.Items[i].Image = cover
			}
		}
	}
	if cover != "" {
		out.Images = append(out.Images, cover)
	}
	return out, nil
}

func chooseRelease(releases []release) *release {
	official := make([]release, 0, len(releases))
	for _, r := range releases {
		if r.Status == "Official" {
			official = append(official, r)
		}
	}
	pick := earliestRelease(official)
	if pick == nil {
		pick = earliestRelease(releases)
	}
	return pick
}

func earliestRelease(releases []release) *release {
	if len(releases) == 0 {
		return nil
	}
	sorted := append([]release(nil), releases...)
	sort.SliceStable(sorted, func(i, j int) bool {
		a, b := releaseSortKey(sorted[i].Date), releaseSortKey(sorted[j].Date)
		if a == "" {
			return false
		}
		if b == "" {
			return true
		}
		return a < b
	})
	return &sorted[0]
}

func releaseSortKey(s string) string {
	s = strings.TrimSpace(s)
	if len(s) >= 10 && s[4] == '-' && s[7] == '-' {
		return s[:10]
	}
	if len(s) >= 4 {
		return s[:4] + "-01-01"
	}
	return ""
}

func releaseGroupDescription(rg releaseGroup) string {
	parts := []string{}
	if rg.PrimaryType != "" {
		parts = append(parts, rg.PrimaryType)
	}
	if len(rg.SecondaryTypes) > 0 {
		parts = append(parts, strings.Join(rg.SecondaryTypes, ", "))
	}
	if rg.Disambiguation != "" {
		parts = append(parts, rg.Disambiguation)
	}
	return strings.Join(parts, " - ")
}

type artist struct {
	ID             string `json:"id"`
	Name           string `json:"name"`
	Type           string `json:"type"`
	Country        string `json:"country"`
	Disambiguation string `json:"disambiguation"`
	Area           *struct {
		Name string `json:"name"`
	} `json:"area"`
	LifeSpan *struct {
		Begin string `json:"begin"`
		End   string `json:"end"`
	} `json:"life-span"`
	ReleaseGroups []releaseGroup `json:"release-groups"`
}

func (p *Provider) PersonDetails(ctx context.Context, identifier string) (media.PersonDetails, error) {
	var out media.PersonDetails
	id := strings.TrimSpace(identifier)
	if id == "" {
		return out, media.ErrNotFound
	}
	params := url.Values{"inc": {"aliases release-groups"}, "fmt": {"json"}}
	var a artist
	if err := p.get(ctx, apiURL+"/artist/"+url.PathEscape(id)+"?"+params.Encode(), &a); err != nil {
		return out, err
	}
	if a.ID == "" && a.Name == "" {
		return out, media.ErrNotFound
	}
	out = media.PersonDetails{
		Source:      media.MusicBrainz,
		Identifier:  id,
		Name:        a.Name,
		Description: artistDescription(a),
		SourceURL:   baseURL + "/artist/" + url.PathEscape(id),
	}
	if a.Area != nil {
		out.Place = a.Area.Name
	}
	bparams := url.Values{
		"artist": {id},
		"fmt":    {"json"},
		"limit":  {"100"},
	}
	var resp recordingSearchResponse
	if err := p.get(ctx, apiURL+"/recording?"+bparams.Encode(), &resp); err != nil {
		return out, err
	}
	for _, r := range resp.Recordings {
		if r.ID == "" || r.Title == "" {
			continue
		}
		_, year := extractDate(r.FirstReleaseDate)
		out.Works = append(out.Works, media.PersonWork{
			Item: media.SearchItem{
				Lot:         media.Music,
				Source:      media.MusicBrainz,
				Identifier:  r.ID,
				Title:       r.Title,
				PublishYear: year,
			},
			Role: "Artist",
		})
	}
	return out, nil
}

func artistDescription(a artist) string {
	parts := []string{}
	if a.Type != "" {
		parts = append(parts, a.Type)
	}
	if a.Country != "" {
		parts = append(parts, "Country: "+a.Country)
	}
	if a.Area != nil && a.Area.Name != "" {
		parts = append(parts, "Area: "+a.Area.Name)
	}
	if a.LifeSpan != nil && (a.LifeSpan.Begin != "" || a.LifeSpan.End != "") {
		begin, end := a.LifeSpan.Begin, a.LifeSpan.End
		if begin == "" {
			begin = "?"
		}
		if end == "" {
			end = "?"
		}
		parts = append(parts, "Active: "+begin+" - "+end)
	}
	if a.Disambiguation != "" {
		parts = append(parts, a.Disambiguation)
	}
	return strings.Join(parts, " - ")
}
