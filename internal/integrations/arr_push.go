package integrations

import (
	"context"
	"fmt"
	"strconv"
	"strings"

	"github.com/rurutheGeek/ikki/internal/media"
	"github.com/rurutheGeek/ikki/internal/providers/common"
)

// arrPush adds movies to Radarr or shows to Sonarr when they are added to a
// collection, like Ryot.
type arrPush struct {
	provider string    // radarr | sonarr
	lot      media.Lot // movie | show
	idKind   string    // tmdb | tvdb
	path     string    // /api/v3/movie | /api/v3/series
}

func NewRadarrPush() Push {
	return arrPush{provider: "radarr", lot: media.Movie, idKind: "tmdb", path: "/api/v3/movie"}
}

func NewSonarrPush() Push {
	return arrPush{provider: "sonarr", lot: media.Show, idKind: "tvdb", path: "/api/v3/series"}
}

func (a arrPush) Provider() string { return a.provider }

func (a arrPush) Fields() []Field {
	return []Field{
		{Name: "base_url", Label: "integration.field.base_url", Type: "url", Required: true},
		{Name: "api_key", Label: "integration.field.api_key", Type: "password", Required: true},
		{Name: "profile_id", Label: "integration.field.profile_id", Type: "number", Required: true},
		{Name: "root_folder", Label: "integration.field.root_folder", Type: "text", Required: true},
		{Name: "tag_ids", Label: "integration.field.tag_ids", Type: "text"},
		{Name: "collections", Label: "integration.field.collections", Type: "text"},
	}
}

// externalID returns the work's id at the given provider (tmdb or tvdb).
func externalID(m PushMetadata, kind string) string {
	if string(m.Source) == kind {
		return m.Identifier
	}
	return m.ExternalIDs[kind]
}

// splitList splits a comma separated setting.
func splitList(s string) []string {
	var out []string
	for _, p := range strings.Split(s, ",") {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return out
}

func (a arrPush) Push(ctx context.Context, settings map[string]string, ev PushEvent) error {
	if ev.Kind != "collection_add" || ev.Metadata.Lot != a.lot {
		return nil
	}
	if want := splitList(settings["collections"]); len(want) > 0 {
		ok := false
		for _, c := range want {
			if strings.EqualFold(c, ev.Collection) || (ev.CollectionSystem != "" && strings.EqualFold(c, ev.CollectionSystem)) {
				ok = true
			}
		}
		if !ok {
			return nil
		}
	}
	id, err := strconv.Atoi(externalID(ev.Metadata, a.idKind))
	if err != nil {
		return fmt.Errorf("%s: %s has no %s id", a.provider, ev.Metadata.Title, a.idKind)
	}
	profile, err := strconv.Atoi(strings.TrimSpace(settings["profile_id"]))
	if err != nil {
		return fmt.Errorf("%s: profile id must be a number", a.provider)
	}
	body := map[string]any{
		"title":            ev.Metadata.Title,
		"qualityProfileId": profile,
		"rootFolderPath":   settings["root_folder"],
		"monitored":        true,
	}
	if a.lot == media.Movie {
		body["tmdbId"] = id
		body["addOptions"] = map[string]any{"searchForMovie": true}
	} else {
		body["tvdbId"] = id
		body["seasonFolder"] = true
		body["addOptions"] = map[string]any{"searchForMissingEpisodes": true}
	}
	var tags []int
	for _, t := range splitList(settings["tag_ids"]) {
		if n, err := strconv.Atoi(t); err == nil {
			tags = append(tags, n)
		}
	}
	if len(tags) > 0 {
		body["tags"] = tags
	}
	u := strings.TrimRight(settings["base_url"], "/") + a.path
	err = common.Do(ctx, "POST", u, map[string]string{"X-Api-Key": settings["api_key"]}, body, nil)
	if common.IsStatus(err, 400) && strings.Contains(err.Error(), "already") {
		return nil // already in Radarr/Sonarr
	}
	return err
}
