// Package providers builds the registry of enabled providers from config.
package providers

import (
	"github.com/rurutheGeek/ikki/internal/config"
	"github.com/rurutheGeek/ikki/internal/media"
	"github.com/rurutheGeek/ikki/internal/providers/anilist"
	"github.com/rurutheGeek/ikki/internal/providers/giantbomb"
	"github.com/rurutheGeek/ikki/internal/providers/googlebooks"
	"github.com/rurutheGeek/ikki/internal/providers/hardcover"
	"github.com/rurutheGeek/ikki/internal/providers/igdb"
	"github.com/rurutheGeek/ikki/internal/providers/mangaupdates"
	"github.com/rurutheGeek/ikki/internal/providers/myanimelist"
	"github.com/rurutheGeek/ikki/internal/providers/openlibrary"
	"github.com/rurutheGeek/ikki/internal/providers/tmdb"
	"github.com/rurutheGeek/ikki/internal/providers/tvdb"
	"github.com/rurutheGeek/ikki/internal/providers/vndb"
	"github.com/rurutheGeek/ikki/internal/store"
)

// New returns providers whose keys are set. Keyless providers are always on.
func New(cfg config.Config, st *store.Store) *media.Registry {
	p := cfg.Providers
	ps := []media.Provider{
		anilist.New(cfg.AniListTitle),
		mangaupdates.New(),
		vndb.New(),
		openlibrary.New(),
	}
	if p.IGDBClientID != "" && p.IGDBClientSecret != "" {
		ps = append(ps, igdb.New(p.IGDBClientID, p.IGDBClientSecret))
	}
	if p.TMDBAccessToken != "" {
		ps = append(ps, tmdb.New(p.TMDBAccessToken, p.TMDBLocale))
	}
	if p.TVDBAPIKey != "" {
		ps = append(ps, tvdb.New(p.TVDBAPIKey))
	}
	if p.GiantBombAPIKey != "" {
		ps = append(ps, giantbomb.New(p.GiantBombAPIKey))
	}
	if p.GoogleBooksAPIKey != "" {
		ps = append(ps, googlebooks.New(p.GoogleBooksAPIKey))
	}
	if p.HardcoverAPIKey != "" {
		ps = append(ps, hardcover.New(p.HardcoverAPIKey))
	}
	if p.MALClientID != "" {
		ps = append(ps, myanimelist.New(p.MALClientID))
	}
	return media.NewRegistry(ps...)
}
