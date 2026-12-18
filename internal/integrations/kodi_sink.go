package integrations

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"

	"github.com/rurutheGeek/ikki/internal/media"
)

// KodiSink receives progress from the Kodi scrobbler add-on.
type KodiSink struct{}

func NewKodiSink() *KodiSink { return &KodiSink{} }

func (KodiSink) Provider() string { return "kodi_sink" }

func (KodiSink) Fields() []Field { return nil }

func kodiGetCI(m map[string]any, key string) (any, bool) {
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

func kodiFloat(v any) (float64, bool) {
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

func kodiInt(v any) (int, bool) {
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

func (KodiSink) Parse(settings map[string]string, r *http.Request, body []byte) ([]Progress, error) {
	dec := json.NewDecoder(bytes.NewReader(body))
	dec.UseNumber()
	var v any
	if err := dec.Decode(&v); err != nil {
		return nil, err
	}
	root, ok := v.(map[string]any)
	if !ok {
		return nil, fmt.Errorf("Kodi payload must be a JSON object")
	}
	lotRaw, ok := kodiGetCI(root, "lot")
	if !ok {
		return nil, fmt.Errorf("Kodi payload is missing lot")
	}
	lotStr, _ := lotRaw.(string)
	lot, ok := media.ParseLot(strings.TrimSpace(lotStr))
	if !ok {
		return nil, fmt.Errorf("Kodi payload has unknown lot %q", lotStr)
	}
	idRaw, ok := kodiGetCI(root, "identifier")
	if !ok {
		return nil, nil
	}
	identifier, _ := idRaw.(string)
	identifier = strings.TrimSpace(identifier)
	if identifier == "" {
		return nil, nil
	}
	var progress float64
	if raw, ok := kodiGetCI(root, "progress"); ok {
		if f, ok := kodiFloat(raw); ok {
			progress = f
		}
	}
	p := Progress{
		Lot:        lot,
		Source:     media.TMDB,
		Identifier: identifier,
		Progress:   progress,
		WatchedOn:  "Kodi",
	}
	if raw, ok := kodiGetCI(root, "show_season_number"); ok {
		p.Season, _ = kodiInt(raw)
	}
	if raw, ok := kodiGetCI(root, "show_episode_number"); ok {
		p.Episode, _ = kodiInt(raw)
	}
	return []Progress{p}, nil
}
