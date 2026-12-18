package integrations

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"mime"
	"mime/multipart"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/rurutheGeek/ikki/internal/media"
)

// PlexSink receives playback webhooks from Plex.
type PlexSink struct{}

func NewPlexSink() *PlexSink { return &PlexSink{} }

func (PlexSink) Provider() string { return "plex_sink" }

func (PlexSink) Fields() []Field {
	return []Field{
		{Name: "plex_username", Label: "integration.field.plex_username", Type: "text"},
	}
}

func plexGetCI(m map[string]any, key string) (any, bool) {
	if v, ok := m[key]; ok {
		return v, true
	}
	for k, v := range m {
		if strings.EqualFold(k, key) {
			return v, true
		}
	}
	return nil, false
}

func plexObj(v any) (map[string]any, bool) {
	m, ok := v.(map[string]any)
	return m, ok
}

func plexChild(v any, key string) (any, bool) {
	m, ok := v.(map[string]any)
	if !ok {
		return nil, false
	}
	return plexGetCI(m, key)
}

func plexString(v any) (string, bool) {
	s, ok := v.(string)
	if !ok {
		return "", false
	}
	return strings.TrimSpace(s), true
}

func plexFloat(v any) (float64, bool) {
	switch x := v.(type) {
	case json.Number:
		f, err := strconv.ParseFloat(x.String(), 64)
		return f, err == nil
	case float64:
		return x, true
	case string:
		f, err := strconv.ParseFloat(strings.TrimSpace(x), 64)
		return f, err == nil
	default:
		return 0, false
	}
}

func plexInt(v any) (int, bool) {
	switch x := v.(type) {
	case json.Number:
		if i, err := strconv.Atoi(x.String()); err == nil {
			return i, true
		}
		if f, err := strconv.ParseFloat(x.String(), 64); err == nil {
			return int(f), true
		}
	case float64:
		return int(x), true
	case string:
		i, err := strconv.Atoi(strings.TrimSpace(x))
		return i, err == nil
	}
	return 0, false
}

func plexExtractPayload(r *http.Request, body []byte) (string, error) {
	if r == nil {
		return string(body), nil
	}
	ct := r.Header.Get("Content-Type")
	mt, params, err := mime.ParseMediaType(ct)
	if err != nil {
		return string(body), nil
	}
	switch strings.ToLower(mt) {
	case "multipart/form-data":
		mr := multipart.NewReader(bytes.NewReader(body), params["boundary"])
		for {
			part, err := mr.NextPart()
			if err == io.EOF {
				break
			}
			if err != nil {
				return "", err
			}
			if part.FormName() == "payload" {
				b, err := io.ReadAll(io.LimitReader(part, 8<<20))
				if err != nil {
					return "", err
				}
				return string(b), nil
			}
		}
		return "", fmt.Errorf("Plex multipart webhook is missing the payload field")
	case "application/x-www-form-urlencoded":
		values, err := url.ParseQuery(string(body))
		if err != nil {
			return "", err
		}
		if payload, ok := values["payload"]; ok && len(payload) > 0 {
			return payload[0], nil
		}
		return "", fmt.Errorf("Plex webhook is missing the payload field")
	}
	return string(body), nil
}

func plexJSONObject(payload string) (map[string]any, error) {
	start := strings.IndexByte(payload, '{')
	end := strings.LastIndexByte(payload, '}')
	if start < 0 || end < start {
		return nil, fmt.Errorf("Plex webhook payload did not contain a JSON object")
	}
	dec := json.NewDecoder(bytes.NewReader([]byte(payload[start : end+1])))
	dec.UseNumber()
	var v any
	if err := dec.Decode(&v); err != nil {
		return nil, fmt.Errorf("Plex webhook payload: %w", err)
	}
	m, ok := v.(map[string]any)
	if !ok {
		return nil, fmt.Errorf("Plex webhook payload did not contain a JSON object")
	}
	return m, nil
}

func plexGUIDIDs(metadata map[string]any) []string {
	var out []string
	for _, key := range []string{"Guid", "guid"} {
		v, ok := plexGetCI(metadata, key)
		if !ok {
			continue
		}
		switch x := v.(type) {
		case string:
			out = append(out, x)
		case []any:
			for _, it := range x {
				switch g := it.(type) {
				case string:
					out = append(out, g)
				case map[string]any:
					for _, k := range []string{"id", "guid"} {
						if raw, ok := plexGetCI(g, k); ok {
							if s, ok := plexString(raw); ok {
								out = append(out, s)
							}
						}
					}
				}
			}
		}
	}
	return out
}

// plexEpisodeIDs reads "tvdb://1", "imdb://tt1" and "tmdb://1" into a map.
func plexEpisodeIDs(ids []string) map[string]string {
	out := map[string]string{}
	for _, id := range ids {
		for _, k := range []string{"tvdb", "imdb", "tmdb"} {
			if pre := k + "://"; strings.HasPrefix(strings.ToLower(id), pre) && out[k] == "" {
				out[k] = strings.TrimSpace(id[len(pre):])
			}
		}
	}
	return out
}

func plexResolveID(ids []string) (media.Source, string, bool) {
	var tmdbID, tvdbID string
	for _, id := range ids {
		lower := strings.ToLower(id)
		if strings.HasPrefix(lower, "tmdb://") && tmdbID == "" {
			tmdbID = strings.TrimSpace(id[len("tmdb://"):])
		}
		if strings.HasPrefix(lower, "tvdb://") && tvdbID == "" {
			tvdbID = strings.TrimSpace(id[len("tvdb://"):])
		}
	}
	if tmdbID != "" {
		return media.TMDB, tmdbID, true
	}
	if tvdbID != "" {
		return media.TVDB, tvdbID, true
	}
	return "", "", false
}

func (PlexSink) Parse(settings map[string]string, r *http.Request, body []byte) ([]Progress, error) {
	payload, err := plexExtractPayload(r, body)
	if err != nil {
		return nil, err
	}
	root, err := plexJSONObject(payload)
	if err != nil {
		return nil, err
	}
	eventRaw, ok := plexGetCI(root, "event")
	if !ok {
		return nil, fmt.Errorf("Plex webhook payload is missing event")
	}
	event, _ := plexString(eventRaw)
	event = strings.ToLower(event)

	configuredUser := strings.TrimSpace(settings["plex_username"])
	if configuredUser == "" {
		configuredUser = strings.TrimSpace(settings["plex_sink_username"])
	}
	if configuredUser != "" {
		account, _ := plexChild(root, "Account")
		titleRaw, _ := plexChild(account, "title")
		payloadUser, _ := plexString(titleRaw)
		if payloadUser != configuredUser {
			return nil, nil
		}
	}

	switch event {
	case "media.scrobble", "media.play", "media.pause", "media.resume", "media.stop":
	default:
		return nil, nil
	}

	metadataRaw, ok := plexChild(root, "Metadata")
	if !ok {
		return nil, fmt.Errorf("Plex webhook payload is missing Metadata")
	}
	metadata, ok := plexObj(metadataRaw)
	if !ok {
		return nil, fmt.Errorf("Plex webhook Metadata is not an object")
	}
	durationRaw, ok := plexChild(metadata, "duration")
	if !ok {
		return nil, fmt.Errorf("plex webhook payload: missing required field `duration`")
	}
	duration, ok := plexFloat(durationRaw)
	if !ok {
		return nil, fmt.Errorf("Plex webhook payload: invalid duration")
	}

	var progress float64
	offsetRaw, hasOffset := plexChild(metadata, "viewOffset")
	if hasOffset && offsetRaw == nil {
		hasOffset = false
	}
	switch {
	case event == "media.scrobble":
		progress = 100
	case hasOffset:
		offset, ok := plexFloat(offsetRaw)
		if !ok {
			return nil, fmt.Errorf("Plex webhook payload: invalid viewOffset")
		}
		if duration == 0 {
			return nil, fmt.Errorf("Plex webhook payload: duration is zero")
		}
		progress = offset / duration * 100
	case event == "media.play":
		progress = 0
	default:
		return nil, nil
	}

	typeRaw, ok := plexChild(metadata, "type")
	if !ok {
		return nil, fmt.Errorf("Plex webhook payload is missing Metadata.type")
	}
	itemType, _ := plexString(typeRaw)
	var lot media.Lot
	switch strings.ToLower(itemType) {
	case "movie":
		lot = media.Movie
	case "episode":
		lot = media.Show
	default:
		return nil, nil
	}

	guids := plexGUIDIDs(metadata)
	var source media.Source
	var identifier string
	var episodeIDs map[string]string
	if lot == media.Show {
		// an episode's Guid holds the episode's IDs; the show is looked up from them
		episodeIDs = plexEpisodeIDs(guids)
	} else if source, identifier, ok = plexResolveID(guids); !ok {
		return nil, nil
	}
	title := ""
	if v, ok := plexChild(metadata, "title"); ok {
		title, _ = plexString(v)
	}
	if lot == media.Show {
		if v, ok := plexChild(metadata, "grandparentTitle"); ok {
			if s, ok := plexString(v); ok && s != "" {
				title = s
			}
		}
	}
	p := Progress{
		Lot:        lot,
		Source:     source,
		Identifier: identifier,
		Title:      title,
		Progress:   progress,
		WatchedOn:  "Plex",
		EpisodeIDs: episodeIDs,
	}
	if lot == media.Show {
		if v, ok := plexChild(metadata, "parentIndex"); ok {
			p.Season, _ = plexInt(v)
		}
		if v, ok := plexChild(metadata, "index"); ok {
			p.Episode, _ = plexInt(v)
		}
	}
	return []Progress{p}, nil
}
