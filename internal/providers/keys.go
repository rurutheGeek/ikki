package providers

import (
	"github.com/rurutheGeek/ikki/internal/config"
	"github.com/rurutheGeek/ikki/internal/media"
	"github.com/rurutheGeek/ikki/internal/providers/giantbomb"
	"github.com/rurutheGeek/ikki/internal/providers/googlebooks"
	"github.com/rurutheGeek/ikki/internal/providers/hardcover"
	"github.com/rurutheGeek/ikki/internal/providers/igdb"
	"github.com/rurutheGeek/ikki/internal/providers/listennotes"
	"github.com/rurutheGeek/ikki/internal/providers/metron"
	"github.com/rurutheGeek/ikki/internal/providers/myanimelist"
	"github.com/rurutheGeek/ikki/internal/providers/spotify"
	"github.com/rurutheGeek/ikki/internal/providers/tmdb"
	"github.com/rurutheGeek/ikki/internal/providers/tvdb"
)

// Keyed is a source that needs a key. The key comes from the environment or,
// when none is set there, from the administrator's page.
type Keyed struct {
	ID     string
	Name   string
	Link   string // where the key is issued
	Source media.Source
	Lots   []media.Lot // what it adds; empty for an importer's key
	Fields []KeyField
	// Build makes the provider; nil when the key only serves an importer.
	Build func(config.Providers) media.Provider
}

// KeyField is one value of a key, named as its issuer names it.
type KeyField struct {
	ID     string
	Label  string
	Secret bool
	Value  func(*config.Providers) *string
}

// AllKeyed lists every source that needs a key.
var AllKeyed = []Keyed{
	{ID: "tmdb", Name: "TMDB", Link: "https://www.themoviedb.org/settings/api", Source: media.TMDB,
		Lots:   []media.Lot{media.Movie, media.Show},
		Fields: []KeyField{{"tmdb_access_token", "API Read Access Token", true, func(p *config.Providers) *string { return &p.TMDBAccessToken }}},
		Build:  func(p config.Providers) media.Provider { return tmdb.New(p.TMDBAccessToken, p.TMDBLocale) }},
	{ID: "tvdb", Name: "TheTVDB", Link: "https://www.thetvdb.com/api-information", Source: media.TVDB,
		Lots:   []media.Lot{media.Movie, media.Show},
		Fields: []KeyField{{"tvdb_api_key", "API Key", true, func(p *config.Providers) *string { return &p.TVDBAPIKey }}},
		Build:  func(p config.Providers) media.Provider { return tvdb.New(p.TVDBAPIKey) }},
	{ID: "igdb", Name: "IGDB", Link: "https://dev.twitch.tv/console/apps", Source: media.IGDB,
		Lots: []media.Lot{media.VideoGame},
		Fields: []KeyField{{"igdb_client_id", "Client ID", false, func(p *config.Providers) *string { return &p.IGDBClientID }},
			{"igdb_client_secret", "Client Secret", true, func(p *config.Providers) *string { return &p.IGDBClientSecret }}},
		Build: func(p config.Providers) media.Provider { return igdb.New(p.IGDBClientID, p.IGDBClientSecret) }},
	{ID: "giant_bomb", Name: "Giant Bomb", Link: "https://www.giantbomb.com/api/", Source: media.GiantBomb,
		Lots:   []media.Lot{media.VideoGame},
		Fields: []KeyField{{"giant_bomb_api_key", "API Key", true, func(p *config.Providers) *string { return &p.GiantBombAPIKey }}},
		Build:  func(p config.Providers) media.Provider { return giantbomb.New(p.GiantBombAPIKey) }},
	{ID: "google_books", Name: "Google Books", Link: "https://console.cloud.google.com/apis/library/books.googleapis.com", Source: media.GoogleBooks,
		Lots:   []media.Lot{media.Book},
		Fields: []KeyField{{"google_books_api_key", "API Key", true, func(p *config.Providers) *string { return &p.GoogleBooksAPIKey }}},
		Build:  func(p config.Providers) media.Provider { return googlebooks.New(p.GoogleBooksAPIKey) }},
	{ID: "hardcover", Name: "Hardcover", Link: "https://hardcover.app/account/api", Source: media.Hardcover,
		Lots:   []media.Lot{media.Book},
		Fields: []KeyField{{"hardcover_api_key", "API Token", true, func(p *config.Providers) *string { return &p.HardcoverAPIKey }}},
		Build:  func(p config.Providers) media.Provider { return hardcover.New(p.HardcoverAPIKey) }},
	{ID: "myanimelist", Name: "MyAnimeList", Link: "https://myanimelist.net/apiconfig", Source: media.MyAnimeList,
		Lots:   []media.Lot{media.Anime, media.Manga},
		Fields: []KeyField{{"mal_client_id", "Client ID", true, func(p *config.Providers) *string { return &p.MALClientID }}},
		Build:  func(p config.Providers) media.Provider { return myanimelist.New(p.MALClientID) }},
	{ID: "listen_notes", Name: "Listen Notes", Link: "https://www.listennotes.com/api/", Source: media.ListenNotes,
		Lots:   []media.Lot{media.Podcast},
		Fields: []KeyField{{"listennotes_api_key", "API Key", true, func(p *config.Providers) *string { return &p.ListenNotesAPIKey }}},
		Build:  func(p config.Providers) media.Provider { return listennotes.New(p.ListenNotesAPIKey) }},
	{ID: "spotify", Name: "Spotify", Link: "https://developer.spotify.com/dashboard", Source: media.Spotify,
		Lots: []media.Lot{media.Music},
		Fields: []KeyField{{"spotify_client_id", "Client ID", false, func(p *config.Providers) *string { return &p.SpotifyClientID }},
			{"spotify_client_secret", "Client Secret", true, func(p *config.Providers) *string { return &p.SpotifyClientSecret }}},
		Build: func(p config.Providers) media.Provider { return spotify.New(p.SpotifyClientID, p.SpotifyClientSecret) }},
	{ID: "metron", Name: "Metron", Link: "https://metron.cloud/accounts/signup/", Source: media.Metron,
		Lots: []media.Lot{media.ComicBook},
		Fields: []KeyField{{"metron_username", "Username", false, func(p *config.Providers) *string { return &p.MetronUsername }},
			{"metron_password", "Password", true, func(p *config.Providers) *string { return &p.MetronPassword }}},
		Build: func(p config.Providers) media.Provider { return metron.New(p.MetronUsername, p.MetronPassword) }},
	{ID: "trakt", Name: "Trakt", Link: "https://trakt.tv/oauth/applications",
		Fields: []KeyField{{"trakt_client_id", "Client ID", true, func(p *config.Providers) *string { return &p.TraktClientID }}}},
}

// Complete reports whether every value of k is present in p.
func (k Keyed) Complete(p config.Providers) bool {
	for _, f := range k.Fields {
		if *f.Value(&p) == "" {
			return false
		}
	}
	return true
}

// FromEnv reports whether the environment sets any value of k. It then wins as
// a whole: a saved value is never mixed with one from the environment.
func (k Keyed) FromEnv(env config.Providers) bool {
	for _, f := range k.Fields {
		if *f.Value(&env) != "" {
			return true
		}
	}
	return false
}

// Merge returns env with the saved values filled in for the sources the
// environment says nothing about. saved is keyed by field ID.
func Merge(env config.Providers, saved map[string]string) config.Providers {
	out := env
	for _, k := range AllKeyed {
		if k.FromEnv(env) {
			continue
		}
		for _, f := range k.Fields {
			*f.Value(&out) = saved[f.ID]
		}
	}
	return out
}
