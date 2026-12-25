// Package integrations implements Ryot-style integrations:
//   - sink: an external app calls ikki's webhook (POST /hooks/{id}) with progress
//   - yank: ikki polls an external server on a schedule
//   - push: ikki tells an external app when something happens
//
// Nothing runs unless a user has created an integration of that kind.
package integrations

import (
	"context"
	"net/http"

	"github.com/rurutheGeek/ikki/internal/media"
)

// Field is a setting the user fills in when creating an integration.
type Field struct {
	Name     string // settings key
	Label    string // i18n key
	Type     string // text | password | url | number | checkbox
	Required bool
}

// Progress is one update from an external app.
type Progress struct {
	Lot            media.Lot    `json:"lot"`
	Source         media.Source `json:"source"` // provider the identifier belongs to (tmdb, anilist, ...)
	Identifier     string       `json:"identifier"`
	Title          string       `json:"title"`    // used when the work is not stored yet
	Progress       float64      `json:"progress"` // percent 0..100
	Season         int          `json:"season"`
	Episode        int          `json:"episode"`
	Chapter        float64      `json:"chapter"`
	Volume         int          `json:"volume"`
	PodcastEpisode int          `json:"podcast_episode"`
	WatchedOn      string       `json:"watched_on"` // e.g. "Jellyfin"
	// OwnedOnly adds the work to the Owned collection without recording progress.
	OwnedOnly bool `json:"owned_only"`
	// Overall means Progress is through the whole work, not through the
	// episode or chapter given.
	Overall bool `json:"overall"`
	// FinishOnly records completion only when the same unit is already in
	// progress here (fetching integrations list finished items again on every run).
	FinishOnly bool `json:"finish_only"`
	// Unmatched marks an item the integration could not identify; it is only
	// reported in the log.
	Unmatched bool `json:"unmatched"`
	// MatchTitle finds an already stored manga or book by Title when Identifier is empty.
	MatchTitle bool `json:"match_title"`
	// EpisodeTitle picks the podcast episode by title when PodcastEpisode is 0.
	EpisodeTitle string `json:"episode_title"`
	// EpisodeIDs are the IDs of a show's episode ("tvdb", "imdb", "tmdb") when
	// the media server does not send the show's own ID. With Identifier
	// empty, the show is looked up from them and from Title (the show's name).
	EpisodeIDs map[string]string `json:"episode_ids"`
}

// Sink parses webhook requests.
type Sink interface {
	Provider() string
	Fields() []Field
	// Parse reads one webhook request. Return no items when the event is not a playback update.
	Parse(settings map[string]string, r *http.Request, body []byte) ([]Progress, error)
}

// Yank pulls progress from an external server.
type Yank interface {
	Provider() string
	Fields() []Field
	Fetch(ctx context.Context, settings map[string]string) ([]Progress, error)
}

// PushEvent is what a push integration is told about.
type PushEvent struct {
	Kind       string `json:"kind"`       // collection_add | completed
	Collection string `json:"collection"` // collection name, for collection_add
	// CollectionSystem is the built-in collection's id (watchlist, owned, ...), or "".
	CollectionSystem string       `json:"collection_system"`
	Metadata         PushMetadata `json:"metadata"`
}

type PushMetadata struct {
	Lot         media.Lot         `json:"lot"`
	Source      media.Source      `json:"source"`
	Identifier  string            `json:"identifier"`
	Title       string            `json:"title"`
	ExternalIDs map[string]string `json:"external_ids"`
	Season      int               `json:"season"`
	Episode     int               `json:"episode"`
}

// Push sends events to an external app.
type Push interface {
	Provider() string
	Fields() []Field
	Push(ctx context.Context, settings map[string]string, ev PushEvent) error
}
