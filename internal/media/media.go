// Package media defines media kinds, sources and the provider interface.
package media

import (
	"context"
	"errors"
	"net/http"
	"time"
)

type Lot string

const (
	Anime       Lot = "anime"
	Manga       Lot = "manga"
	VideoGame   Lot = "video_game"
	Movie       Lot = "movie"
	Show        Lot = "show"
	Book        Lot = "book"
	AudioBook   Lot = "audio_book"
	Podcast     Lot = "podcast"
	Music       Lot = "music"
	ComicBook   Lot = "comic_book"
	VisualNovel Lot = "visual_novel"
)

// Lots are the kinds of ikki itself, in display order. AllLots has those of
// plugins as well.
var Lots = []Lot{Anime, Manga, VideoGame, Movie, Show, Book, AudioBook, Podcast, Music, ComicBook, VisualNovel}

func ParseLot(s string) (Lot, bool) {
	for _, l := range Lots {
		if string(l) == s {
			return l, true
		}
	}
	if k := KindOf(Lot(s)); k != nil {
		return k.Lot, true
	}
	return "", false
}

type Source string

const (
	Custom       Source = "custom"
	AniList      Source = "anilist"
	MyAnimeList  Source = "myanimelist"
	MangaUpdates Source = "manga_updates"
	IGDB         Source = "igdb"
	GiantBomb    Source = "giant_bomb"
	TMDB         Source = "tmdb"
	TVDB         Source = "tvdb"
	OpenLibrary  Source = "openlibrary"
	GoogleBooks  Source = "google_books"
	Hardcover    Source = "hardcover"
	Audible      Source = "audible"
	ITunes       Source = "itunes"
	ListenNotes  Source = "listennotes"
	MusicBrainz  Source = "music_brainz"
	Spotify      Source = "spotify"
	YoutubeMusic Source = "youtube_music"
	Metron       Source = "metron"
	VNDB         Source = "vndb"
)

// LotSources lists the sources for each lot, preferred first (same as Ryot).
var LotSources = map[Lot][]Source{
	Anime:       {AniList, MyAnimeList},
	Manga:       {AniList, MyAnimeList, MangaUpdates},
	VideoGame:   {IGDB, GiantBomb},
	Movie:       {TMDB, TVDB},
	Show:        {TMDB, TVDB},
	Book:        {OpenLibrary, GoogleBooks, Hardcover},
	AudioBook:   {Audible},
	Podcast:     {ITunes, ListenNotes},
	Music:       {MusicBrainz, Spotify, YoutubeMusic},
	ComicBook:   {Metron},
	VisualNovel: {VNDB},
}

// State of one consumption.
type SeenState string

const (
	InProgress SeenState = "in_progress"
	OnAHold    SeenState = "on_a_hold"
	Dropped    SeenState = "dropped"
	Completed  SeenState = "completed"
)

var ErrNotFound = errors.New("not found")

// SearchItem is one search result.
type SearchItem struct {
	Lot         Lot    `json:"lot"`
	Source      Source `json:"source"`
	Identifier  string `json:"identifier"`
	Title       string `json:"title"`
	TitleJa     string `json:"title_ja,omitempty"`
	Image       string `json:"image,omitempty"`
	PublishYear int    `json:"publish_year,omitempty"`
	Note        string `json:"note,omitempty"` // tells results with the same title apart
}

type SearchResults struct {
	Items   []SearchItem `json:"items"`
	Total   int          `json:"total"`
	HasNext bool         `json:"has_next"`
}

type PersonRef struct {
	Source     Source `json:"source"`
	Identifier string `json:"identifier"`
	Name       string `json:"name"`
	Role       string `json:"role"`
	Character  string `json:"character,omitempty"`
	Image      string `json:"image,omitempty"`
}

// FreeCreator is a credit without a person page at the source.
type FreeCreator struct {
	Name  string `json:"name"`
	Role  string `json:"role"`
	Image string `json:"image,omitempty"`
}

type GroupRef struct {
	Source     Source   `json:"source"`
	Identifier string   `json:"identifier"`
	Title      string   `json:"title"`
	Part       int      `json:"part,omitempty"`
	Images     []string `json:"images,omitempty"`
}

// Details is everything a provider knows about one work.
type Details struct {
	Lot              Lot               `json:"lot"`
	Source           Source            `json:"source"`
	Identifier       string            `json:"identifier"`
	Title            string            `json:"title"`
	TitleJa          string            `json:"title_ja,omitempty"`
	OriginalTitle    string            `json:"original_title,omitempty"`
	Description      string            `json:"description,omitempty"`
	PublishYear      int               `json:"publish_year,omitempty"`
	PublishDate      string            `json:"publish_date,omitempty"` // YYYY-MM-DD
	ProductionStatus string            `json:"production_status,omitempty"`
	ProviderRating   float64           `json:"provider_rating,omitempty"` // 0..100
	IsNSFW           bool              `json:"is_nsfw,omitempty"`
	OriginalLanguage string            `json:"original_language,omitempty"`
	SourceURL        string            `json:"source_url,omitempty"`
	Images           []string          `json:"images,omitempty"`
	Genres           []string          `json:"genres,omitempty"`
	People           []PersonRef       `json:"people,omitempty"`
	FreeCreators     []FreeCreator     `json:"free_creators,omitempty"`
	Groups           []GroupRef        `json:"groups,omitempty"`
	Suggestions      []SearchItem      `json:"suggestions,omitempty"`
	Specifics        Specifics         `json:"specifics"`
	ExternalIDs      map[string]string `json:"external_ids,omitempty"`
	Novel            bool              `json:"novel,omitempty"` // a manga source lists novels as well
}

// Specifics holds per-lot details. Only the fields for the lot are set.
type Specifics struct {
	// anime
	Episodes       int             `json:"episodes,omitempty"`
	AiringSchedule []AiringEpisode `json:"airing_schedule,omitempty"`
	// manga / comic
	Chapters float64 `json:"chapters,omitempty"`
	Volumes  int     `json:"volumes,omitempty"`
	// book / comic
	Pages int `json:"pages,omitempty"`
	// movie / audiobook / music (minutes)
	Runtime int `json:"runtime,omitempty"`
	// video game
	Platforms  []string    `json:"platforms,omitempty"`
	TimeToBeat *TimeToBeat `json:"time_to_beat,omitempty"`
	// show
	Seasons []Season `json:"seasons,omitempty"`
	// podcast
	PodcastEpisodes      []PodcastEpisode `json:"podcast_episodes,omitempty"`
	TotalPodcastEpisodes int              `json:"total_podcast_episodes,omitempty"`
	// visual novel
	Length int `json:"length,omitempty"` // minutes
	// music
	Album            string `json:"album,omitempty"`
	ByVariousArtists bool   `json:"by_various_artists,omitempty"`
	// kinds of plugins
	Fields Fields `json:"fields,omitempty"`
}

type AiringEpisode struct {
	Episode  int    `json:"episode"`
	AiringAt string `json:"airing_at"` // RFC3339
}

type TimeToBeat struct {
	Hastily    int `json:"hastily,omitempty"` // minutes
	Normally   int `json:"normally,omitempty"`
	Completely int `json:"completely,omitempty"`
}

type Season struct {
	Number      int       `json:"number"`
	Name        string    `json:"name"`
	PublishDate string    `json:"publish_date,omitempty"`
	Image       string    `json:"image,omitempty"`
	Episodes    []Episode `json:"episodes"`
}

type Episode struct {
	Number      int    `json:"number"`
	Name        string `json:"name"`
	PublishDate string `json:"publish_date,omitempty"`
	Runtime     int    `json:"runtime,omitempty"`
	Image       string `json:"image,omitempty"`
	Overview    string `json:"overview,omitempty"`
}

type PodcastEpisode struct {
	Number      int    `json:"number"`
	ID          string `json:"id"`
	Title       string `json:"title"`
	PublishDate string `json:"publish_date,omitempty"`
	Runtime     int    `json:"runtime,omitempty"`
	Overview    string `json:"overview,omitempty"`
	Image       string `json:"image,omitempty"`
}

type GroupDetails struct {
	Lot         Lot          `json:"lot"`
	Source      Source       `json:"source"`
	Identifier  string       `json:"identifier"`
	Title       string       `json:"title"`
	Description string       `json:"description,omitempty"`
	Images      []string     `json:"images,omitempty"`
	SourceURL   string       `json:"source_url,omitempty"`
	Items       []SearchItem `json:"items"`
}

type PersonDetails struct {
	Source      Source       `json:"source"`
	Identifier  string       `json:"identifier"`
	Name        string       `json:"name"`
	Description string       `json:"description,omitempty"`
	Gender      string       `json:"gender,omitempty"`
	BirthDate   string       `json:"birth_date,omitempty"`
	DeathDate   string       `json:"death_date,omitempty"`
	Place       string       `json:"place,omitempty"`
	Website     string       `json:"website,omitempty"`
	Images      []string     `json:"images,omitempty"`
	SourceURL   string       `json:"source_url,omitempty"`
	Works       []PersonWork `json:"works,omitempty"`
	// Undated: the source lists all works but not when they came out, so what
	// was not listed before is new.
	Undated bool `json:"undated,omitempty"`
}

type PersonWork struct {
	Item      SearchItem `json:"item"`
	Role      string     `json:"role"`
	Character string     `json:"character,omitempty"`
	Release   string     `json:"release,omitempty"`  // 2027, 2027-03 or 2027-03-18
	Upcoming  bool       `json:"upcoming,omitempty"` // the source says that it is to come
	Minor     bool       `json:"minor,omitempty"`    // an edition, an extra, or a small part in it: no news
}

// Provider fetches works from one external source.
type Provider interface {
	Source() Source
	Lots() []Lot
	Search(ctx context.Context, lot Lot, query string, page int) (SearchResults, error)
	Details(ctx context.Context, lot Lot, identifier string) (Details, error)
}

// GroupProvider is implemented by providers that have series/franchise pages.
type GroupProvider interface {
	GroupDetails(ctx context.Context, lot Lot, identifier string) (GroupDetails, error)
}

// PersonProvider is implemented by providers that have person/company pages.
type PersonProvider interface {
	PersonDetails(ctx context.Context, identifier string) (PersonDetails, error)
}

// HTTP is the shared client for providers.
var HTTP = &http.Client{Timeout: 20 * time.Second}

// UserAgent is sent to every provider.
var UserAgent = "ikki (+https://github.com/rurutheGeek/ikki)"
