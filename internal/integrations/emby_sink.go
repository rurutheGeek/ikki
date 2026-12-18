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

// EmbySink receives playback webhooks from Emby.
type EmbySink struct{}

func NewEmbySink() *EmbySink { return &EmbySink{} }

func (EmbySink) Provider() string { return "emby_sink" }

func (EmbySink) Fields() []Field { return nil }

func embyGetCI(m map[string]any, key string) (any, bool) {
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

func embyObj(v any) (map[string]any, bool) {
	m, ok := v.(map[string]any)
	return m, ok
}

func embyChild(v any, key string) (any, bool) {
	m, ok := v.(map[string]any)
	if !ok {
		return nil, false
	}
	return embyGetCI(m, key)
}

func embyString(v any) (string, bool) {
	switch x := v.(type) {
	case string:
		s := strings.TrimSpace(x)
		return s, s != ""
	case json.Number:
		return x.String(), true
	default:
		return "", false
	}
}

func embyFloat(v any) (float64, bool) {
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

func embyInt(v any) (int, bool) {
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

func embyDecodeObject(body []byte) (map[string]any, error) {
	dec := json.NewDecoder(bytes.NewReader(body))
	dec.UseNumber()
	var v any
	if err := dec.Decode(&v); err != nil {
		return nil, err
	}
	m, ok := v.(map[string]any)
	if !ok {
		return nil, fmt.Errorf("Emby payload must be a JSON object")
	}
	return m, nil
}

func embyPayload(r *http.Request, body []byte) ([]byte, error) {
	if r == nil {
		return body, nil
	}
	ct := r.Header.Get("Content-Type")
	mt, params, err := mime.ParseMediaType(ct)
	if err != nil || !strings.EqualFold(mt, "multipart/form-data") {
		return body, nil
	}
	mr := multipart.NewReader(bytes.NewReader(body), params["boundary"])
	fields := map[string][]byte{}
	for {
		part, err := mr.NextPart()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, err
		}
		name := strings.ToLower(part.FormName())
		if name == "" {
			continue
		}
		b, err := io.ReadAll(io.LimitReader(part, 8<<20))
		if err != nil {
			return nil, err
		}
		if _, exists := fields[name]; !exists {
			fields[name] = b
		}
	}
	if len(fields) == 0 {
		return nil, fmt.Errorf("Emby multipart webhook has no fields")
	}
	// Some senders (and Ryot's router) deliver a single JSON payload field.
	for _, key := range []string{"payload", "data"} {
		if raw, ok := fields[key]; ok && len(bytes.TrimSpace(raw)) > 0 {
			return raw, nil
		}
	}
	// Emby's native multipart format sends each property as its own part.
	obj := map[string]any{}
	canonical := map[string]string{
		"event":        "Event",
		"user":         "User",
		"item":         "Item",
		"series":       "Series",
		"playbackinfo": "PlaybackInfo",
		"session":      "Session",
	}
	for name, raw := range fields {
		key, ok := canonical[name]
		if !ok {
			continue
		}
		trimmed := bytes.TrimSpace(raw)
		if len(trimmed) == 0 {
			continue
		}
		var v any
		dec := json.NewDecoder(bytes.NewReader(trimmed))
		dec.UseNumber()
		if err := dec.Decode(&v); err == nil {
			obj[key] = v
			continue
		}
		if key == "Event" {
			obj[key] = string(trimmed)
		}
	}
	if len(obj) == 0 {
		return nil, fmt.Errorf("Emby multipart webhook has no recognized fields")
	}
	return json.Marshal(obj)
}

func embyProviderIDs(v any, provider string) string {
	m, ok := embyObj(v)
	if !ok {
		return ""
	}
	ids, ok := embyChild(m, "ProviderIds")
	if !ok {
		return ""
	}
	idsObj, ok := embyObj(ids)
	if !ok {
		return ""
	}
	raw, ok := embyGetCI(idsObj, provider)
	if !ok {
		return ""
	}
	s, _ := embyString(raw)
	return s
}

func embyResolveID(tmdbID, tvdbID string) (media.Source, string, bool) {
	if tmdbID != "" {
		return media.TMDB, tmdbID, true
	}
	if tvdbID != "" {
		return media.TVDB, tvdbID, true
	}
	return "", "", false
}

func (EmbySink) Parse(settings map[string]string, r *http.Request, body []byte) ([]Progress, error) {
	raw, err := embyPayload(r, body)
	if err != nil {
		return nil, err
	}
	root, err := embyDecodeObject(raw)
	if err != nil {
		return nil, err
	}
	itemRaw, ok := embyChild(root, "Item")
	if !ok {
		return nil, fmt.Errorf("Emby payload is missing Item")
	}
	item, ok := embyObj(itemRaw)
	if !ok {
		return nil, fmt.Errorf("Emby payload Item is not an object")
	}
	typeRaw, ok := embyChild(item, "Type")
	if !ok {
		return nil, fmt.Errorf("Emby payload is missing Item.Type")
	}
	itemType, ok := embyString(typeRaw)
	if !ok {
		return nil, fmt.Errorf("Emby payload is missing Item.Type")
	}

	runtimeRaw, ok := embyChild(item, "RunTimeTicks")
	if !ok {
		return nil, fmt.Errorf("No run time associated with this media")
	}
	runtime, ok := embyFloat(runtimeRaw)
	if !ok {
		return nil, fmt.Errorf("No run time associated with this media")
	}
	var position float64
	var hasPosition bool
	if pi, ok := embyChild(root, "PlaybackInfo"); ok {
		if v, ok := embyChild(pi, "PositionTicks"); ok {
			position, hasPosition = embyFloat(v)
		}
	}
	if !hasPosition {
		if session, ok := embyChild(root, "Session"); ok {
			if ps, ok := embyChild(session, "PlayState"); ok {
				if v, ok := embyChild(ps, "PositionTicks"); ok {
					position, hasPosition = embyFloat(v)
				}
			}
		}
	}
	if !hasPosition {
		return nil, fmt.Errorf("No position associated with this media")
	}
	if runtime == 0 {
		return nil, fmt.Errorf("Run time is zero, cannot compute progress")
	}

	itemProviderIds, _ := embyChild(item, "ProviderIds")
	var tmdbID, tvdbID string
	var lot media.Lot
	switch {
	case strings.EqualFold(itemType, "Movie"):
		lot = media.Movie
		tmdbID = embyProviderIDs(item, "tmdb")
		tvdbID = embyProviderIDs(item, "tvdb")
	case strings.EqualFold(itemType, "Episode"):
		lot = media.Show
		if series, ok := embyChild(root, "Series"); ok {
			tmdbID = embyProviderIDs(series, "tmdb")
			tvdbID = embyProviderIDs(series, "tvdb")
		}
	default:
		return nil, nil
	}
	source, identifier, ok := embyResolveID(tmdbID, tvdbID)
	var episodeIDs map[string]string
	if !ok && lot == media.Show {
		// only the episode's own IDs: the show is looked up from them and its name
		episodeIDs = map[string]string{}
		if m, ok := embyObj(itemProviderIds); ok {
			ids := map[string]any{"ProviderIds": m}
			for _, k := range []string{"tvdb", "imdb", "tmdb"} {
				if v := embyProviderIDs(ids, k); v != "" {
					episodeIDs[k] = v
				}
			}
		}
		ok = true
	}
	if !ok {
		return nil, nil
	}

	season, _ := func() (int, bool) {
		v, ok := embyChild(item, "ParentIndexNumber")
		if !ok {
			return 0, false
		}
		return embyInt(v)
	}()
	episode, _ := func() (int, bool) {
		v, ok := embyChild(item, "IndexNumber")
		if !ok {
			return 0, false
		}
		return embyInt(v)
	}()

	title := ""
	if v, ok := embyChild(item, "Name"); ok {
		title, _ = embyString(v)
	}
	if lot == media.Show {
		if v, ok := embyChild(item, "SeriesName"); ok {
			if s, ok := embyString(v); ok && s != "" {
				title = s
			}
		}
	}
	p := Progress{
		Lot:        lot,
		Source:     source,
		Identifier: identifier,
		Title:      title,
		Progress:   position / runtime * 100,
		WatchedOn:  "Emby",
		EpisodeIDs: episodeIDs,
	}
	if lot == media.Show {
		p.Season = season
		p.Episode = episode
	}
	return []Progress{p}, nil
}
