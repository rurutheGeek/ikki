package tmdb

import (
	"context"
	"net/url"
	"strconv"
	"strings"
)

// FindShow finds the TMDb show an episode belongs to. Media servers such as
// Plex send only the IDs of the episode, not of its show (Ryot does the same
// lookup). ids maps "tvdb", "imdb" or "tmdb" to the episode's ID there.
// It returns "" when nothing matches for sure.
func (p *Provider) FindShow(ctx context.Context, ids map[string]string, showTitle string) (string, error) {
	for _, src := range []string{"tvdb", "imdb"} {
		id := strings.TrimSpace(ids[src])
		if id == "" {
			continue
		}
		var res struct {
			Episodes []struct {
				ShowID int `json:"show_id"`
			} `json:"tv_episode_results"`
		}
		if err := p.get(ctx, "/find/"+url.PathEscape(id), url.Values{"external_source": {src + "_id"}}, &res); err != nil {
			return "", err
		}
		if len(res.Episodes) > 0 && res.Episodes[0].ShowID > 0 {
			return strconv.Itoa(res.Episodes[0].ShowID), nil
		}
	}
	showTitle = strings.TrimSpace(showTitle)
	if showTitle == "" {
		return "", nil
	}
	// by title: only a single show with exactly that name is taken
	var res struct {
		Results []struct {
			ID           int    `json:"id"`
			Name         string `json:"name"`
			OriginalName string `json:"original_name"`
		} `json:"results"`
	}
	if err := p.get(ctx, "/search/tv", url.Values{"query": {showTitle}}, &res); err != nil {
		return "", err
	}
	found := ""
	for _, r := range res.Results {
		if strings.EqualFold(r.Name, showTitle) || strings.EqualFold(r.OriginalName, showTitle) {
			if found != "" {
				return "", nil // two shows with that name: unsure
			}
			found = strconv.Itoa(r.ID)
		}
	}
	return found, nil
}
