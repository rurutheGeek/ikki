// Package providers builds the registry of enabled providers from config.
package providers

import (
	"github.com/rurutheGeek/ikki/internal/config"
	"github.com/rurutheGeek/ikki/internal/media"
	"github.com/rurutheGeek/ikki/internal/providers/anilist"
	"github.com/rurutheGeek/ikki/internal/providers/audible"
	"github.com/rurutheGeek/ikki/internal/providers/itunes"
	"github.com/rurutheGeek/ikki/internal/providers/mangaupdates"
	"github.com/rurutheGeek/ikki/internal/providers/musicbrainz"
	"github.com/rurutheGeek/ikki/internal/providers/openlibrary"
	"github.com/rurutheGeek/ikki/internal/providers/vndb"
	"github.com/rurutheGeek/ikki/internal/providers/youtubemusic"
	"github.com/rurutheGeek/ikki/internal/store"
)

// New returns the providers usable with the environment's keys. Keyless ones
// are always on; keys saved on the admin page are added by the server.
func New(cfg config.Config, st *store.Store) *media.Registry {
	p := cfg.Providers
	reg := media.NewRegistry(anilist.New(cfg.AniListTitle), mangaupdates.New(), vndb.New(), openlibrary.New(),
		audible.New(p.AudibleLocale), itunes.New(p.ITunesLocale), musicbrainz.New(), youtubemusic.New())
	for _, k := range AllKeyed {
		if k.Build != nil && k.Complete(p) {
			reg.Set(k.Source, k.Build(p))
		}
	}
	return reg
}
