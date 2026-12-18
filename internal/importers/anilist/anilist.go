// Package anilist imports an AniList GDPR data export (JSON).
package anilist

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"strconv"
	"time"

	"github.com/rurutheGeek/ikki/internal/media"
	"github.com/rurutheGeek/ikki/internal/transfer"
)

type Importer struct{}

func New() *Importer { return &Importer{} }

func (*Importer) Name() string { return "anilist" }

func (*Importer) Fields() []transfer.Field {
	return []transfer.Field{{Name: "file", Label: "import.field.file", Type: "file", Required: true}}
}

// flexFloat accepts both JSON numbers and numeric strings.
type flexFloat float64

func (f *flexFloat) UnmarshalJSON(b []byte) error {
	b = bytes.TrimSpace(b)
	if len(b) == 0 || string(b) == "null" {
		*f = 0
		return nil
	}
	if b[0] == '"' {
		var s string
		if err := json.Unmarshal(b, &s); err != nil {
			return err
		}
		if s == "" {
			*f = 0
			return nil
		}
		v, err := strconv.ParseFloat(s, 64)
		if err != nil {
			return err
		}
		*f = flexFloat(v)
		return nil
	}
	var v float64
	if err := json.Unmarshal(b, &v); err != nil {
		return err
	}
	*f = flexFloat(v)
	return nil
}

type anilistExport struct {
	User struct {
		CustomLists struct {
			Anime []string `json:"anime"`
			Manga []string `json:"manga"`
		} `json:"custom_lists"`
	} `json:"user"`
	Lists []struct {
		ID          uint64          `json:"id"`
		Progress    int             `json:"progress"`
		Score       flexFloat       `json:"score"`
		SeriesID    int64           `json:"series_id"`
		SeriesType  int             `json:"series_type"`
		ProgressVol int             `json:"progress_volume"`
		Notes       *string         `json:"notes"`
		UpdatedAt   *string         `json:"updated_at"`
		CustomLists json.RawMessage `json:"custom_lists"`
	} `json:"lists"`
	Reviews []struct {
		ID         uint64    `json:"id"`
		Private    int       `json:"private"`
		Text       string    `json:"text"`
		SeriesID   int64     `json:"series_id"`
		Score      flexFloat `json:"score"`
		Summary    string    `json:"summary"`
		SeriesType int       `json:"series_type"`
		UpdatedAt  string    `json:"updated_at"`
	} `json:"reviews"`
	Favourites []struct {
		FavouriteID   int64 `json:"favourite_id"`
		FavouriteType int   `json:"favourite_type"`
	} `json:"favourites"`
}

func seriesLot(seriesType int) media.Lot {
	if seriesType == 1 {
		return media.Manga
	}
	return media.Anime
}

func favouriteLot(favouriteType int) media.Lot {
	if favouriteType == 1 {
		return media.Anime
	}
	return media.Manga
}

func parseDate(s string) (time.Time, error) {
	t, err := time.Parse("2006-01-02 15:04:05", s)
	if err != nil {
		return time.Time{}, fmt.Errorf("anilist: invalid date %q: %w", s, err)
	}
	return t.UTC(), nil
}

func (i *Importer) Convert(ctx context.Context, _ map[string]string, file io.Reader) (transfer.CompleteExport, error) {
	var out transfer.CompleteExport
	if file == nil {
		return out, fmt.Errorf("no file")
	}
	var data anilistExport
	if err := json.NewDecoder(file).Decode(&data); err != nil {
		return out, err
	}

	animeLists := make(map[int]string, len(data.User.CustomLists.Anime))
	for idx, name := range data.User.CustomLists.Anime {
		animeLists[idx] = name
	}
	mangaLists := make(map[int]string, len(data.User.CustomLists.Manga))
	for idx, name := range data.User.CustomLists.Manga {
		mangaLists[idx] = name
	}

	for _, item := range data.Lists {
		lot := seriesLot(item.SeriesType)
		progress := item.Progress
		if item.ProgressVol > progress {
			progress = item.ProgressVol
		}
		if progress < 0 {
			progress = 0
		}
		mi := transfer.MetadataItem{
			Lot:         lot,
			SourceID:    strconv.FormatUint(item.ID, 10),
			Identifier:  strconv.FormatInt(item.SeriesID, 10),
			Source:      media.AniList,
			Reviews:     []transfer.Rating{},
			Collections: []transfer.CollectionEntity{},
			SeenHistory: []transfer.Seen{},
		}
		var endedOn *time.Time
		if item.UpdatedAt != nil && *item.UpdatedAt != "" {
			if t, err := parseDate(*item.UpdatedAt); err == nil {
				endedOn = &t // a bad date loses only the date, not the import
			}
		}
		for num := 1; num <= progress; num++ {
			seen := transfer.Seen{
				ProvidersConsumedOn: []string{"anilist"},
			}
			if endedOn != nil {
				t := *endedOn
				seen.EndedOn = &t
			}
			if lot == media.Anime {
				n := num
				seen.AnimeEpisodeNumber = &n
			} else {
				c := float64(num)
				seen.MangaChapterNumber = &c
			}
			mi.SeenHistory = append(mi.SeenHistory, seen)
		}
		indices, err := parseCustomLists(item.CustomLists)
		if err != nil {
			return out, err
		}
		for _, idx := range indices {
			var name string
			var ok bool
			if lot == media.Anime {
				name, ok = animeLists[idx]
			} else {
				name, ok = mangaLists[idx]
			}
			if ok {
				mi.Collections = append(mi.Collections, transfer.CollectionEntity{CollectionName: name})
			}
		}
		review := transfer.Rating{}
		if item.Score > 0 {
			r := float64(item.Score)
			review.Rating = &r
		}
		if item.Notes != nil && *item.Notes != "" {
			text := *item.Notes
			review.Review = &transfer.Review{Text: &text}
		}
		mi.Reviews = append(mi.Reviews, review)
		out.Metadata = append(out.Metadata, mi)
	}

	for _, rv := range data.Reviews {
		lot := seriesLot(rv.SeriesType)
		visibility := "public"
		if rv.Private == 1 {
			visibility = "private"
		}
		entireText := rv.Summary + "\n\n" + rv.Text
		score := float64(rv.Score)
		date, _ := parseDate(rv.UpdatedAt) // a bad date loses only the date
		out.Metadata = append(out.Metadata, transfer.MetadataItem{
			Lot:        lot,
			SourceID:   strconv.FormatUint(rv.ID, 10),
			Identifier: strconv.FormatInt(rv.SeriesID, 10),
			Source:     media.AniList,
			Reviews: []transfer.Rating{{
				Rating: &score,
				Review: &transfer.Review{
					Text:       &entireText,
					Visibility: visibility,
					Date:       &date,
				},
			}},
			Collections: []transfer.CollectionEntity{},
			SeenHistory: []transfer.Seen{},
		})
	}

	for _, fav := range data.Favourites {
		out.Metadata = append(out.Metadata, transfer.MetadataItem{
			Lot:        favouriteLot(fav.FavouriteType),
			SourceID:   "",
			Identifier: strconv.FormatInt(fav.FavouriteID, 10),
			Source:     media.AniList,
			Reviews:    []transfer.Rating{},
			Collections: []transfer.CollectionEntity{
				{CollectionName: "Favorite"},
			},
			SeenHistory: []transfer.Seen{},
		})
	}
	return out, nil
}

func parseCustomLists(raw json.RawMessage) ([]int, error) {
	raw = bytes.TrimSpace(raw)
	if len(raw) == 0 || string(raw) == "null" {
		return nil, nil
	}
	var inner []byte
	if raw[0] == '"' {
		var s string
		if err := json.Unmarshal(raw, &s); err != nil {
			return nil, err
		}
		if s == "" {
			return nil, nil
		}
		inner = []byte(s)
	} else {
		inner = raw
	}
	var indices []int
	if err := json.Unmarshal(inner, &indices); err != nil {
		return nil, fmt.Errorf("anilist: invalid custom_lists: %w", err)
	}
	return indices, nil
}
