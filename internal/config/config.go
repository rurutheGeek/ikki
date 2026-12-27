// Package config reads settings from IKKI_* environment variables.
package config

import (
	"os"
	"strconv"
	"strings"
)

type Config struct {
	Listen            string // IKKI_LISTEN
	DataDir           string // IKKI_DATA_DIR
	BaseURL           string // IKKI_BASE_URL, used for OIDC callbacks and links
	DefaultLang       string // IKKI_DEFAULT_LANGUAGE
	DisableSignup     bool   // IKKI_DISABLE_SIGNUP
	SecureCookies     bool   // IKKI_SECURE_COOKIES
	LocalAuthDisabled bool   // IKKI_DISABLE_LOCAL_AUTH
	// Translation fixes the translation switch: "on" or "off". Empty leaves
	// it to the admin settings page.
	Translation string // IKKI_TRANSLATION
	PluginList  string // IKKI_PLUGIN_LIST, the address of another list of plugins

	OIDC struct {
		Issuer       string // IKKI_OIDC_ISSUER
		ClientID     string // IKKI_OIDC_CLIENT_ID
		ClientSecret string // IKKI_OIDC_CLIENT_SECRET
		ButtonLabel  string // IKKI_OIDC_BUTTON_LABEL
		AutoCreate   bool   // IKKI_OIDC_AUTO_CREATE_USERS
	}

	AniListTitle string // IKKI_ANILIST_PREFERRED_TITLE: romaji | english | native

	Providers Providers
}

// Providers holds API keys. A provider without its key is disabled. Keys not
// set here can be entered on the administrator's settings page.
type Providers struct {
	MALClientID         string // IKKI_MAL_CLIENT_ID
	IGDBClientID        string // IKKI_IGDB_CLIENT_ID
	IGDBClientSecret    string // IKKI_IGDB_CLIENT_SECRET
	GiantBombAPIKey     string // IKKI_GIANT_BOMB_API_KEY
	TMDBAccessToken     string // IKKI_TMDB_ACCESS_TOKEN
	TraktClientID       string // IKKI_TRAKT_CLIENT_ID (Trakt import)
	TMDBLocale          string // IKKI_TMDB_LOCALE
	TVDBAPIKey          string // IKKI_TVDB_API_KEY
	GoogleBooksAPIKey   string // IKKI_GOOGLE_BOOKS_API_KEY
	HardcoverAPIKey     string // IKKI_HARDCOVER_API_KEY
	ListenNotesAPIKey   string // IKKI_LISTENNOTES_API_KEY
	SpotifyClientID     string // IKKI_SPOTIFY_CLIENT_ID
	SpotifyClientSecret string // IKKI_SPOTIFY_CLIENT_SECRET
	MetronUsername      string // IKKI_METRON_USERNAME
	MetronPassword      string // IKKI_METRON_PASSWORD
	AudibleLocale       string // IKKI_AUDIBLE_LOCALE
	ITunesLocale        string // IKKI_ITUNES_LOCALE
}

func Load() Config {
	var c Config
	c.Listen = env("IKKI_LISTEN", ":8000")
	c.DataDir = env("IKKI_DATA_DIR", "./data")
	c.BaseURL = strings.TrimRight(env("IKKI_BASE_URL", "http://localhost:8000"), "/")
	c.DefaultLang = env("IKKI_DEFAULT_LANGUAGE", "en")
	c.DisableSignup = envBool("IKKI_DISABLE_SIGNUP", false)
	c.SecureCookies = envBool("IKKI_SECURE_COOKIES", strings.HasPrefix(c.BaseURL, "https://"))
	c.LocalAuthDisabled = envBool("IKKI_DISABLE_LOCAL_AUTH", false)
	switch v := strings.ToLower(env("IKKI_TRANSLATION", "")); v {
	case "on", "off":
		c.Translation = v
	}
	c.PluginList = env("IKKI_PLUGIN_LIST", "")
	c.OIDC.Issuer = env("IKKI_OIDC_ISSUER", "")
	c.OIDC.ClientID = env("IKKI_OIDC_CLIENT_ID", "")
	c.OIDC.ClientSecret = env("IKKI_OIDC_CLIENT_SECRET", "")
	c.OIDC.ButtonLabel = env("IKKI_OIDC_BUTTON_LABEL", "OpenID Connect")
	c.OIDC.AutoCreate = envBool("IKKI_OIDC_AUTO_CREATE_USERS", true)
	c.AniListTitle = env("IKKI_ANILIST_PREFERRED_TITLE", "romaji")
	p := &c.Providers
	p.MALClientID = env("IKKI_MAL_CLIENT_ID", "")
	p.IGDBClientID = env("IKKI_IGDB_CLIENT_ID", "")
	p.IGDBClientSecret = env("IKKI_IGDB_CLIENT_SECRET", "")
	p.GiantBombAPIKey = env("IKKI_GIANT_BOMB_API_KEY", "")
	p.TMDBAccessToken = env("IKKI_TMDB_ACCESS_TOKEN", "")
	p.TraktClientID = env("IKKI_TRAKT_CLIENT_ID", "")
	locale := "en-US"
	if c.DefaultLang == "ja" {
		locale = "ja-JP" // movie and show titles in the server's language
	}
	p.TMDBLocale = env("IKKI_TMDB_LOCALE", locale)
	p.TVDBAPIKey = env("IKKI_TVDB_API_KEY", "")
	p.GoogleBooksAPIKey = env("IKKI_GOOGLE_BOOKS_API_KEY", "")
	p.HardcoverAPIKey = env("IKKI_HARDCOVER_API_KEY", "")
	p.ListenNotesAPIKey = env("IKKI_LISTENNOTES_API_KEY", "")
	p.SpotifyClientID = env("IKKI_SPOTIFY_CLIENT_ID", "")
	p.SpotifyClientSecret = env("IKKI_SPOTIFY_CLIENT_SECRET", "")
	p.MetronUsername = env("IKKI_METRON_USERNAME", "")
	p.MetronPassword = env("IKKI_METRON_PASSWORD", "")
	p.AudibleLocale = env("IKKI_AUDIBLE_LOCALE", "us")
	p.ITunesLocale = env("IKKI_ITUNES_LOCALE", "en_us")
	return c
}

// OIDCEnabled reports whether OpenID Connect login is configured.
func (c Config) OIDCEnabled() bool {
	return c.OIDC.Issuer != "" && c.OIDC.ClientID != ""
}

func env(k, def string) string {
	if v, ok := os.LookupEnv(k); ok && v != "" {
		return v
	}
	if f, ok := os.LookupEnv(k + "_FILE"); ok && f != "" {
		if b, err := os.ReadFile(f); err == nil {
			return strings.TrimSpace(string(b))
		}
	}
	return def
}

func envBool(k string, def bool) bool {
	v := env(k, "")
	if v == "" {
		return def
	}
	b, err := strconv.ParseBool(v)
	if err != nil {
		return def
	}
	return b
}
