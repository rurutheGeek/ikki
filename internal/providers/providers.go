// Package providers builds the registry of enabled providers from config.
package providers

import (
	"github.com/rurutheGeek/ikki/internal/config"
	"github.com/rurutheGeek/ikki/internal/media"
	"github.com/rurutheGeek/ikki/internal/providers/anilist"
	"github.com/rurutheGeek/ikki/internal/providers/audible"
	"github.com/rurutheGeek/ikki/internal/providers/giantbomb"
	"github.com/rurutheGeek/ikki/internal/providers/googlebooks"
	"github.com/rurutheGeek/ikki/internal/providers/hardcover"
	"github.com/rurutheGeek/ikki/internal/providers/igdb"
	"github.com/rurutheGeek/ikki/internal/providers/itunes"
	"github.com/rurutheGeek/ikki/internal/providers/listennotes"
	"github.com/rurutheGeek/ikki/internal/providers/mangaupdates"
	"github.com/rurutheGeek/ikki/internal/providers/metron"
	"github.com/rurutheGeek/ikki/internal/providers/musicbrainz"
	"github.com/rurutheGeek/ikki/internal/providers/myanimelist"
	"github.com/rurutheGeek/ikki/internal/providers/openlibrary"
	"github.com/rurutheGeek/ikki/internal/providers/spotify"
	"github.com/rurutheGeek/ikki/internal/providers/tmdb"
	"github.com/rurutheGeek/ikki/internal/providers/tvdb"
	"github.com/rurutheGeek/ikki/internal/providers/vndb"
	"github.com/rurutheGeek/ikki/internal/providers/youtubemusic"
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
	ps = append(ps, audible.New(p.AudibleLocale), itunes.New(p.ITunesLocale), musicbrainz.New(), youtubemusic.New())
	if p.SpotifyClientID != "" && p.SpotifyClientSecret != "" {
		ps = append(ps, spotify.New(p.SpotifyClientID, p.SpotifyClientSecret))
	}
	if p.MetronUsername != "" && p.MetronPassword != "" {
		ps = append(ps, metron.New(p.MetronUsername, p.MetronPassword))
	}
	if p.ListenNotesAPIKey != "" {
		ps = append(ps, listennotes.New(p.ListenNotesAPIKey))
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
