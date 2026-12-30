// Package transfer imports and exports user data in Ryot's CompleteExport JSON
// format, so data can move between Ryot and ikki.
package transfer

import (
	"encoding/json"
	"time"

	"github.com/rurutheGeek/ikki/internal/media"
)

// CompleteExport mirrors Ryot's export.
type CompleteExport struct {
	Collections    []CollectionItem `json:"collections,omitempty"`
	People         []PersonItem     `json:"people,omitempty"`
	Metadata       []MetadataItem   `json:"metadata,omitempty"`
	MetadataGroups []GroupItem      `json:"metadata_groups,omitempty"`

	// Records are the other lists of the file, by name; plugins declare which are theirs.
	Records map[string][]json.RawMessage `json:"-"`
}

type MetadataItem struct {
	Lot         media.Lot          `json:"lot"`
	SourceID    string             `json:"source_id"` // human readable title
	Identifier  string             `json:"identifier"`
	Source      media.Source       `json:"source"`
	Reviews     []Rating           `json:"reviews"`
	Collections []CollectionEntity `json:"collections"`
	SeenHistory []Seen             `json:"seen_history"`
	Memo        string             `json:"memo,omitempty"`    // ikki only
	Details     *media.Details     `json:"details,omitempty"` // ikki only: a work entered by hand, which no source knows
}

type GroupItem struct {
	Title       string             `json:"title"`
	Lot         media.Lot          `json:"lot"`
	Identifier  string             `json:"identifier"`
	Source      media.Source       `json:"source"`
	Reviews     []Rating           `json:"reviews"`
	Collections []CollectionEntity `json:"collections"`
}

type PersonItem struct {
	Name        string             `json:"name"`
	Identifier  string             `json:"identifier"`
	Source      media.Source       `json:"source"`
	Reviews     []Rating           `json:"reviews"`
	Collections []CollectionEntity `json:"collections"`
}

type Seen struct {
	State                string     `json:"state,omitempty"`
	Progress             *float64   `json:"progress,omitempty"`
	EndedOn              *time.Time `json:"ended_on,omitempty"`
	StartedOn            *time.Time `json:"started_on,omitempty"`
	ShowSeasonNumber     *int       `json:"show_season_number,omitempty"`
	ShowEpisodeNumber    *int       `json:"show_episode_number,omitempty"`
	AnimeEpisodeNumber   *int       `json:"anime_episode_number,omitempty"`
	MangaVolumeNumber    *int       `json:"manga_volume_number,omitempty"`
	MangaChapterNumber   *float64   `json:"manga_chapter_number,omitempty"`
	PodcastEpisodeNumber *int       `json:"podcast_episode_number,omitempty"`
	ManualTimeSpent      *float64   `json:"manual_time_spent,omitempty"` // minutes here, seconds in the file
	ProvidersConsumedOn  []string   `json:"providers_consumed_on,omitempty"`
	Platform             string     `json:"platform,omitempty"`   // ikki only
	Completion           string     `json:"completion,omitempty"` // ikki only

	Fields media.Fields `json:"fields,omitempty"` // ikki only: of a kind that a plugin adds

	newestFirst bool // read from a file of Ryot
}

type Review struct {
	Text       *string    `json:"text,omitempty"`
	Spoiler    *bool      `json:"spoiler,omitempty"`
	Date       *time.Time `json:"date,omitempty"`
	Visibility string     `json:"visibility,omitempty"` // public | private
}

type ReviewComment struct {
	ID        string    `json:"id"`
	Text      string    `json:"text"`
	CreatedOn time.Time `json:"created_on"`
	LikedBy   []string  `json:"liked_by"`
	User      Named     `json:"user"`
}

type Named struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// Rating is a rating and/or review. Rating is 0..100.
type Rating struct {
	Rating               *float64        `json:"rating,omitempty"`
	ShowSeasonNumber     *int            `json:"show_season_number,omitempty"`
	ShowEpisodeNumber    *int            `json:"show_episode_number,omitempty"`
	AnimeEpisodeNumber   *int            `json:"anime_episode_number,omitempty"`
	PodcastEpisodeNumber *int            `json:"podcast_episode_number,omitempty"`
	MangaChapterNumber   *float64        `json:"manga_chapter_number,omitempty"`
	Review               *Review         `json:"review,omitempty"`
	Comments             []ReviewComment `json:"comments,omitempty"`
}

type CollectionEntity struct {
	Rank           float64        `json:"rank"`
	CollectionID   string         `json:"collection_id"`
	CollectionName string         `json:"collection_name"`
	CreatedOn      time.Time      `json:"created_on"`
	CreatorUserID  string         `json:"creator_user_id"`
	LastUpdatedOn  time.Time      `json:"last_updated_on"`
	Information    map[string]any `json:"information,omitempty"`
}

type CollectionItem struct {
	ID                  string          `json:"id"`
	Count               int             `json:"count"`
	Name                string          `json:"name"`
	IsDefault           bool            `json:"is_default"`
	Description         *string         `json:"description,omitempty"`
	Creator             Named           `json:"creator"`
	Collaborators       []Collaborator  `json:"collaborators"`
	InformationTemplate []TemplateField `json:"information_template,omitempty"`
	Reviews             []Rating        `json:"reviews,omitempty"` // ikki only
}

type Collaborator struct {
	Collaborator Named `json:"collaborator"`
}

type TemplateField struct {
	Name        string `json:"name"`
	Description string `json:"description"`
	Lot         string `json:"lot"` // String, Number, ...: see ryotField
	Required    *bool  `json:"required,omitempty"`
}

func ptr[T any](v T) *T { return &v }
