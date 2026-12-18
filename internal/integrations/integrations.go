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
	Lot            media.Lot
	Source         media.Source // provider the identifier belongs to (tmdb, anilist, ...)
	Identifier     string
	Title          string  // used when the work is not stored yet
	Progress       float64 // percent 0..100
	Season         int
	Episode        int
	Chapter        float64
	Volume         int
	PodcastEpisode int
	WatchedOn      string // e.g. "Jellyfin"
	// OwnedOnly adds the work to the Owned collection without recording progress.
	OwnedOnly bool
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
	Kind       string // collection_add | completed
	Collection string // collection name, for collection_add
	Metadata   PushMetadata
}

type PushMetadata struct {
	Lot         media.Lot
	Source      media.Source
	Identifier  string
	Title       string
	ExternalIDs map[string]string
	Season      int
	Episode     int
}

// Push sends events to an external app.
type Push interface {
	Provider() string
	Fields() []Field
	Push(ctx context.Context, settings map[string]string, ev PushEvent) error
}
