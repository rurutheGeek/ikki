// Package providers builds the registry of enabled providers from config.
package providers

import (
	"github.com/rurutheGeek/ikki/internal/config"
	"github.com/rurutheGeek/ikki/internal/media"
	"github.com/rurutheGeek/ikki/internal/providers/anilist"
	"github.com/rurutheGeek/ikki/internal/store"
)

// New returns providers whose keys are set. Keyless providers are always on.
func New(cfg config.Config, st *store.Store) *media.Registry {
	ps := []media.Provider{
		anilist.New(cfg.AniListTitle),
	}
	return media.NewRegistry(ps...)
}
