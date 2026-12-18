// Package trakt imports movies and shows from a public Trakt user profile.
package trakt

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/rurutheGeek/ikki/internal/media"
	"github.com/rurutheGeek/ikki/internal/providers/common"
	"github.com/rurutheGeek/ikki/internal/transfer"
)

type Importer struct{}

func New() *Importer { return &Importer{} }

func (*Importer) Name() string { return "trakt" }

func (*Importer) Fields() []transfer.Field {
	return []transfer.Field{{Name: "username", Label: "import.field.username", Type: "text", Required: true}}
}

const apiVersion = "2"

// apiBase is swapped out by tests.
var apiBase = "https://api.trakt.tv"

type ids struct {
	Trakt *uint64 `json:"trakt"`
	TMDB  *uint64 `json:"tmdb"`
}

type item struct {
	IDs    ids    `json:"ids"`
	Season *int   `json:"season"`
	Number *int   `json:"number"`
	Title  string `json:"title"`
}

type comment struct {
	Comment   string  `json:"comment"`
	Spoiler   bool    `json:"spoiler"`
	CreatedAt *string `json:"created_at"`
}

type listItem struct {
	Show      *item    `json:"show"`
	Movie     *item    `json:"movie"`
	Season    *item    `json:"season"`
	Episode   *item    `json:"episode"`
	Rating    *float64 `json:"rating"`
	Comment   *comment `json:"comment"`
	RatedAt   *string  `json:"rated_at"`
	WatchedAt *string  `json:"watched_at"`
}

type listResponse struct {
	IDs         ids        `json:"ids"`
	Name        string     `json:"name"`
	Description *string    `json:"description"`
	Items       []listItem `json:"items"`
}

func boolPtr(v bool) *bool { return &v }

func parseTime(s *string) *time.Time {
	if s == nil || strings.TrimSpace(*s) == "" {
		return nil
	}
	t, err := time.Parse(time.RFC3339Nano, *s)
	if err != nil {
		return nil
	}
	t = t.UTC()
	return &t
}

func titleCase(s string) string {
	var words []string
	var cur []rune
	flush := func() {
		if len(cur) > 0 {
			words = append(words, string(cur))
			cur = nil
		}
	}
	for _, r := range s {
		if !unicode.IsLetter(r) && !unicode.IsDigit(r) {
			flush()
			continue
		}
		if len(cur) > 0 && unicode.IsUpper(r) && (unicode.IsLower(cur[len(cur)-1]) || unicode.IsDigit(cur[len(cur)-1])) {
			flush()
		}
		cur = append(cur, r)
	}
	flush()
	for i, w := range words {
		rs := []rune(strings.ToLower(w))
		if len(rs) > 0 {
			rs[0] = unicode.ToUpper(rs[0])
		}
		words[i] = string(rs)
	}
	return strings.Join(words, " ")
}

func processItem(it listItem) (transfer.MetadataItem, bool) {
	var itm *item
	var lot media.Lot
	switch {
	case it.Movie != nil:
		itm, lot = it.Movie, media.Movie
	case it.Show != nil:
		itm, lot = it.Show, media.Show
	default:
		return transfer.MetadataItem{}, false
	}
	if itm.IDs.Trakt == nil || itm.IDs.TMDB == nil {
		return transfer.MetadataItem{}, false
	}
	return transfer.MetadataItem{
		Lot:         lot,
		SourceID:    strconv.FormatUint(*itm.IDs.Trakt, 10),
		Identifier:  strconv.FormatUint(*itm.IDs.TMDB, 10),
		Source:      media.TMDB,
		Reviews:     []transfer.Rating{},
		Collections: []transfer.CollectionEntity{},
		SeenHistory: []transfer.Seen{},
	}, true
}

func showCoordinates(it listItem) (*int, *int) {
	if it.Season != nil {
		return it.Season.Number, nil
	}
	if it.Episode != nil {
		return it.Episode.Season, it.Episode.Number
	}
	if it.Show != nil {
		return it.Show.Season, it.Show.Number
	}
	return nil, nil
}

func historyCoordinates(it listItem) (*int, *int) {
	if it.Episode != nil {
		return it.Episode.Season, it.Episode.Number
	}
	return nil, nil
}

func headers(clientID string) map[string]string {
	return map[string]string{
		"Content-Type":      "application/json",
		"trakt-api-key":     clientID,
		"trakt-api-version": apiVersion,
	}
}

// clientIDFromOpts reads the Trakt API client ID that ikki passes in.
func clientIDFromOpts(opts map[string]string) string {
	return strings.TrimSpace(opts["trakt_client_id"])
}

func historyPageCount(ctx context.Context, u string, h map[string]string) (int, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodHead, u, nil)
	if err != nil {
		return 0, err
	}
	req.Header.Set("User-Agent", media.UserAgent)
	req.Header.Set("Accept", "application/json")
	for k, v := range h {
		req.Header.Set(k, v)
	}
	resp, err := media.HTTP.Do(req)
	if err != nil {
		return 0, err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 {
		return 0, fmt.Errorf("HEAD %s: %s", u, resp.Status)
	}
	raw := strings.TrimSpace(resp.Header.Get("X-Pagination-Page-Count"))
	if raw == "" {
		return 0, fmt.Errorf("trakt: missing pagination header")
	}
	n, err := strconv.Atoi(raw)
	if err != nil {
		return 0, fmt.Errorf("trakt: invalid pagination count %q", raw)
	}
	return n, nil
}

func (i *Importer) Convert(ctx context.Context, opts map[string]string, _ io.Reader) (transfer.CompleteExport, error) {
	var out transfer.CompleteExport
	username := strings.TrimSpace(opts["username"])
	if username == "" {
		return out, fmt.Errorf("trakt: username is required")
	}
	h := headers(clientIDFromOpts(opts))
	base := apiBase + "/users/" + url.PathEscape(username)

	var lists []listResponse
	if err := common.GetJSON(ctx, base+"/lists", h, &lists); err != nil {
		return out, err
	}
	for idx := range lists {
		if lists[idx].IDs.Trakt == nil {
			continue
		}
		var items []listItem
		u := fmt.Sprintf("%s/lists/%d/items", base, *lists[idx].IDs.Trakt)
		if err := common.GetJSON(ctx, u, h, &items); err != nil {
			return out, err
		}
		lists[idx].Items = items
	}
	for _, name := range []string{"watchlist", "favorites"} {
		var items []listItem
		if err := common.GetJSON(ctx, base+"/"+name, h, &items); err != nil {
			return out, err
		}
		lists = append(lists, listResponse{Name: name, Items: items})
	}

	for _, typ := range []string{"movies", "shows"} {
		var items []listItem
		if err := common.GetJSON(ctx, base+"/collection/"+typ, h, &items); err != nil {
			return out, err
		}
		for _, it := range items {
			if md, ok := processItem(it); ok {
				md.Collections = append(md.Collections, transfer.CollectionEntity{CollectionName: "Owned"})
				out.Metadata = append(out.Metadata, md)
			}
		}
	}

	for _, typ := range []string{"movies", "shows", "seasons", "episodes"} {
		var items []listItem
		if err := common.GetJSON(ctx, base+"/ratings/"+typ, h, &items); err != nil {
			return out, err
		}
		for _, it := range items {
			md, ok := processItem(it)
			if !ok {
				continue
			}
			season, episode := showCoordinates(it)
			rating := transfer.Rating{
				ShowSeasonNumber:  season,
				ShowEpisodeNumber: episode,
				Review: &transfer.Review{
					Date:    parseTime(it.RatedAt),
					Spoiler: boolPtr(false),
				},
			}
			if it.Rating != nil {
				v := *it.Rating * 10
				rating.Rating = &v
			}
			md.Reviews = append(md.Reviews, rating)
			out.Metadata = append(out.Metadata, md)
		}
	}

	for _, l := range lists {
		name := titleCase(l.Name)
		for _, it := range l.Items {
			md, ok := processItem(it)
			if !ok {
				continue
			}
			md.Collections = append(md.Collections, transfer.CollectionEntity{CollectionName: name})
			out.Metadata = append(out.Metadata, md)
		}
	}

	pages, err := historyPageCount(ctx, base+"/history?limit=1000", h)
	if err != nil {
		return out, fmt.Errorf("trakt history: %w", err) // not a silent partial import
	}
	var histories []listItem
	for page := 1; page <= pages; page++ {
		var items []listItem
		u := fmt.Sprintf("%s/history?limit=1000&page=%d", base, page)
		if err := common.GetJSON(ctx, u, h, &items); err != nil {
			return out, err
		}
		histories = append(histories, items...)
	}
	watchedTime := func(it listItem) time.Time {
		if t := parseTime(it.WatchedAt); t != nil {
			return *t
		}
		return time.Time{}
	}
	sort.SliceStable(histories, func(a, b int) bool {
		return watchedTime(histories[a]).Before(watchedTime(histories[b]))
	})
	for _, it := range histories {
		md, ok := processItem(it)
		if !ok {
			continue
		}
		season, episode := historyCoordinates(it)
		if md.Lot == media.Show && (season == nil || episode == nil) {
			continue
		}
		md.SeenHistory = append(md.SeenHistory, transfer.Seen{
			EndedOn:             parseTime(it.WatchedAt),
			ShowSeasonNumber:    season,
			ShowEpisodeNumber:   episode,
			ProvidersConsumedOn: []string{"trakt"},
		})
		out.Metadata = append(out.Metadata, md)
	}

	for _, l := range lists {
		ci := transfer.CollectionItem{Name: titleCase(l.Name)}
		if l.Description != nil && *l.Description != "" {
			desc := *l.Description
			ci.Description = &desc
		}
		out.Collections = append(out.Collections, ci)
	}
	return out, nil
}
