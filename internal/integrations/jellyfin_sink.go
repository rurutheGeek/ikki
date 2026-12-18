package integrations

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"mime"
	"mime/multipart"
	"net/http"
	"strconv"
	"strings"

	"github.com/rurutheGeek/ikki/internal/media"
)

// JellyfinSink receives progress webhooks from Jellyfin's webhook plugins.
type JellyfinSink struct{}

func NewJellyfinSink() *JellyfinSink { return &JellyfinSink{} }

func (JellyfinSink) Provider() string { return "jellyfin_sink" }

func (JellyfinSink) Fields() []Field {
	return []Field{
		{Name: "jellyfin_sink_username", Label: "integration.field.jellyfin_sink_username", Type: "text"},
		{Name: "jellyfin_sink_metadata_provider", Label: "integration.field.jellyfin_sink_metadata_provider", Type: "text"},
	}
}

func jfGetCI(m map[string]any, key string) (any, bool) {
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

func jfObj(v any) (map[string]any, bool) {
	m, ok := v.(map[string]any)
	return m, ok
}

func jfChild(v any, key string) (any, bool) {
	m, ok := v.(map[string]any)
	if !ok {
		return nil, false
	}
	return jfGetCI(m, key)
}

func jfStringValue(v any) (string, bool) {
	switch x := v.(type) {
	case string:
		s := strings.TrimSpace(x)
		if s == "" {
			return "", false
		}
		return s, true
	case json.Number:
		return x.String(), true
	case float64:
		return strconv.FormatFloat(x, 'f', -1, 64), true
	case bool:
		return strconv.FormatBool(x), true
	default:
		return "", false
	}
}

func jfFloatValue(v any) (float64, bool) {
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

func jfIntValue(v any) (int, bool) {
	switch x := v.(type) {
	case json.Number:
		if i, err := strconv.Atoi(x.String()); err == nil {
			return i, true
		}
		if f, err := strconv.ParseFloat(x.String(), 64); err == nil {
			return int(f), true
		}
		return 0, false
	case float64:
		return int(x), true
	case string:
		i, err := strconv.Atoi(strings.TrimSpace(x))
		return i, err == nil
	default:
		return 0, false
	}
}

func jfBoolValue(v any) (bool, bool) {
	switch x := v.(type) {
	case bool:
		return x, true
	case json.Number:
		if i, err := strconv.Atoi(x.String()); err == nil {
			return i != 0, true
		}
		return false, false
	case float64:
		return x != 0, true
	case string:
		switch strings.ToLower(strings.TrimSpace(x)) {
		case "true", "1", "yes", "y":
			return true, true
		case "false", "0", "no", "n":
			return false, true
		}
	}
	return false, false
}

func jfFirstFlat(m map[string]any, keys []string) (any, bool) {
	for _, k := range keys {
		if v, ok := jfGetCI(m, k); ok {
			return v, true
		}
	}
	return nil, false
}

func jfStringField(root map[string]any, flatKeys, itemKeys []string) (string, bool) {
	if v, ok := jfFirstFlat(root, flatKeys); ok {
		if s, ok := jfStringValue(v); ok {
			return s, true
		}
	}
	if item, ok := jfGetCI(root, "Item"); ok {
		if m, ok := jfObj(item); ok {
			if v, ok := jfFirstFlat(m, itemKeys); ok {
				if s, ok := jfStringValue(v); ok {
					return s, true
				}
			}
		}
	}
	return "", false
}

func jfIntField(root map[string]any, flatKeys, itemKeys []string) (int, bool) {
	if v, ok := jfFirstFlat(root, flatKeys); ok {
		if n, ok := jfIntValue(v); ok {
			return n, true
		}
	}
	if item, ok := jfGetCI(root, "Item"); ok {
		if m, ok := jfObj(item); ok {
			if v, ok := jfFirstFlat(m, itemKeys); ok {
				if n, ok := jfIntValue(v); ok {
					return n, true
				}
			}
		}
	}
	return 0, false
}

func jfFloatField(root map[string]any, flatKeys, itemKeys []string) (float64, bool) {
	if v, ok := jfFirstFlat(root, flatKeys); ok {
		if f, ok := jfFloatValue(v); ok {
			return f, true
		}
	}
	if item, ok := jfGetCI(root, "Item"); ok {
		if m, ok := jfObj(item); ok {
			if v, ok := jfFirstFlat(m, itemKeys); ok {
				if f, ok := jfFloatValue(v); ok {
					return f, true
				}
			}
		}
	}
	return 0, false
}

func jfBoolField(root map[string]any, flatKeys, itemKeys []string) (bool, bool) {
	if v, ok := jfFirstFlat(root, flatKeys); ok {
		if b, ok := jfBoolValue(v); ok {
			return b, true
		}
	}
	if item, ok := jfGetCI(root, "Item"); ok {
		if m, ok := jfObj(item); ok {
			if v, ok := jfFirstFlat(m, itemKeys); ok {
				if b, ok := jfBoolValue(v); ok {
					return b, true
				}
			}
		}
	}
	return false, false
}

func jfNestedProviderID(root map[string]any, section, provider string) (string, bool) {
	sec, ok := jfGetCI(root, section)
	if !ok {
		return "", false
	}
	ids, ok := jfChild(sec, "ProviderIds")
	if !ok {
		return "", false
	}
	m, ok := jfObj(ids)
	if !ok {
		return "", false
	}
	v, ok := jfGetCI(m, provider)
	if !ok {
		return "", false
	}
	return jfStringValue(v)
}

func jfItemProviderID(root map[string]any, provider string) (string, bool) {
	if v, ok := jfGetCI(root, "Provider_"+provider); ok {
		if s, ok := jfStringValue(v); ok {
			return s, true
		}
	}
	if v, ok := jfGetCI(root, provider); ok {
		if s, ok := jfStringValue(v); ok {
			return s, true
		}
	}
	return jfNestedProviderID(root, "Item", provider)
}

func jfSeriesProviderID(root map[string]any, provider string) (string, bool) {
	if v, ok := jfGetCI(root, "SeriesProvider_"+provider); ok {
		if s, ok := jfStringValue(v); ok {
			return s, true
		}
	}
	return jfNestedProviderID(root, "Series", provider)
}

func jfDecodeObject(body []byte) (map[string]any, error) {
	dec := json.NewDecoder(bytes.NewReader(body))
	dec.UseNumber()
	var v any
	if err := dec.Decode(&v); err != nil {
		return nil, err
	}
	m, ok := v.(map[string]any)
	if !ok {
		return nil, fmt.Errorf("Jellyfin payload must be a JSON object")
	}
	return m, nil
}

func jfPayloadBody(r *http.Request, body []byte) ([]byte, error) {
	if r == nil {
		return body, nil
	}
	ct := r.Header.Get("Content-Type")
	mt, params, err := mime.ParseMediaType(ct)
	if err != nil || !strings.EqualFold(mt, "multipart/form-data") {
		return body, nil
	}
	mr := multipart.NewReader(bytes.NewReader(body), params["boundary"])
	for {
		part, err := mr.NextPart()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, err
		}
		if part.FormName() == "payload" {
			return io.ReadAll(io.LimitReader(part, 8<<20))
		}
	}
	return nil, fmt.Errorf("multipart webhook is missing the payload field")
}

func jfResolveID(tmdbID, tvdbID, provider string) (media.Source, string, bool) {
	useTVDB := strings.EqualFold(strings.TrimSpace(provider), "tvdb")
	if useTVDB && tvdbID != "" {
		return media.TVDB, tvdbID, true
	}
	if tmdbID != "" {
		return media.TMDB, tmdbID, true
	}
	if tvdbID != "" {
		return media.TVDB, tvdbID, true
	}
	return "", "", false
}

func (JellyfinSink) Parse(settings map[string]string, r *http.Request, body []byte) ([]Progress, error) {
	raw, err := jfPayloadBody(r, body)
	if err != nil {
		return nil, err
	}
	root, err := jfDecodeObject(raw)
	if err != nil {
		return nil, err
	}
	eventName, ok := jfStringField(root, []string{"NotificationType", "Event"}, nil)
	if !ok {
		return nil, fmt.Errorf("Jellyfin payload is missing NotificationType or Event")
	}
	switch strings.ToLower(eventName) {
	case "play":
		eventName = "PlaybackStart"
	case "stop":
		eventName = "PlaybackStop"
	case "progress", "pause", "resume":
		eventName = "PlaybackProgress"
	}
	if strings.EqualFold(eventName, "MarkUnplayed") {
		return nil, nil
	}
	itemType, ok := jfStringField(root, []string{"ItemType"}, []string{"Type"})
	if !ok {
		return nil, fmt.Errorf("Jellyfin payload is missing ItemType")
	}

	position, hasPosition := jfFloatField(root, []string{"PlaybackPositionTicks", "PositionTicks"}, []string{"PositionTicks"})
	if !hasPosition {
		if session, ok := jfGetCI(root, "Session"); ok {
			if ps, ok := jfChild(session, "PlayState"); ok {
				if v, ok := jfChild(ps, "PositionTicks"); ok {
					position, hasPosition = jfFloatValue(v)
				}
			}
		}
	}
	runtime, hasRuntime := jfFloatField(root, []string{"RunTimeTicks", "RuntimeTicks"}, []string{"RunTimeTicks"})
	playedToCompletion, _ := jfBoolField(root, []string{"PlayedToCompletion"}, []string{"PlayedToCompletion"})

	username, _ := jfStringField(root, []string{"NotificationUsername", "Username"}, nil)
	if username == "" {
		if user, ok := jfGetCI(root, "User"); ok {
			if v, ok := jfChild(user, "Name"); ok {
				username, _ = jfStringValue(v)
			}
		}
	}
	configuredUser := strings.TrimSpace(settings["jellyfin_sink_username"])
	if configuredUser == "" {
		configuredUser = strings.TrimSpace(settings["username"])
	}
	if configuredUser != "" {
		if strings.TrimSpace(username) != configuredUser {
			return nil, nil
		}
	}

	isEpisode := strings.EqualFold(itemType, "Episode")
	var tmdbID, tvdbID string
	if isEpisode {
		tmdbID, _ = jfSeriesProviderID(root, "tmdb")
		tvdbID, _ = jfSeriesProviderID(root, "tvdb")
	} else {
		tmdbID, _ = jfItemProviderID(root, "tmdb")
		tvdbID, _ = jfItemProviderID(root, "tvdb")
	}

	season, _ := jfIntField(root, []string{"SeasonNumber", "SeasonNumber00", "SeasonNumber000", "ParentIndexNumber"}, []string{"ParentIndexNumber", "SeasonNumber"})
	episode, _ := jfIntField(root, []string{"EpisodeNumber", "EpisodeNumber00", "EpisodeNumber000", "IndexNumber"}, []string{"IndexNumber", "EpisodeNumber"})
	seriesName, _ := jfStringField(root, []string{"SeriesName"}, []string{"SeriesName"})
	if isEpisode && seriesName == "" {
		if series, ok := jfGetCI(root, "Series"); ok {
			if v, ok := jfChild(series, "Name"); ok {
				seriesName, _ = jfStringValue(v)
			}
		}
	}
	itemName, _ := jfStringField(root, []string{"Name"}, []string{"Name"})

	markPlayed := strings.EqualFold(eventName, "MarkPlayed")
	supported := markPlayed ||
		strings.EqualFold(eventName, "PlaybackStart") ||
		strings.EqualFold(eventName, "PlaybackStop") ||
		strings.EqualFold(eventName, "PlaybackProgress")
	if !supported {
		return nil, nil
	}

	var lot media.Lot
	switch {
	case strings.EqualFold(itemType, "Movie"):
		lot = media.Movie
	case isEpisode:
		lot = media.Show
	default:
		return nil, nil
	}

	provider := settings["jellyfin_sink_metadata_provider"]
	if strings.TrimSpace(provider) == "" {
		provider = settings["metadata_provider"]
	}
	source, identifier, ok := jfResolveID(tmdbID, tvdbID, provider)
	var episodeIDs map[string]string
	if !ok && isEpisode {
		// the webhook plugin sends only the episode's own IDs: look the show up from them
		episodeIDs = map[string]string{}
		for _, k := range []string{"tvdb", "imdb", "tmdb"} {
			if v, ok := jfItemProviderID(root, k); ok && v != "" {
				episodeIDs[k] = v
			}
		}
		ok = len(episodeIDs) > 0 || seriesName != ""
	}
	if !ok {
		return nil, nil
	}

	progress := 100.0
	if !markPlayed && !playedToCompletion {
		if !hasPosition || !hasRuntime {
			return nil, fmt.Errorf("Jellyfin payload has no playback ticks despite PlayedToCompletion being false")
		}
		if runtime == 0 {
			return nil, fmt.Errorf("Run time is zero, cannot compute progress")
		}
		progress = position / runtime * 100
	}
	title := itemName
	if isEpisode && seriesName != "" {
		title = seriesName
	}
	p := Progress{
		Lot:        lot,
		Source:     source,
		Identifier: identifier,
		Title:      title,
		Progress:   progress,
		WatchedOn:  "Jellyfin",
		EpisodeIDs: episodeIDs,
	}
	if isEpisode {
		p.Season = season
		p.Episode = episode
	}
	return []Progress{p}, nil
}
