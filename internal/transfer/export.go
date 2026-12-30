package transfer

import (
	"context"
	"encoding/json"
	"io"
	"strings"
	"time"

	"github.com/rurutheGeek/ikki/internal/db"
	"github.com/rurutheGeek/ikki/internal/media"
	"github.com/rurutheGeek/ikki/internal/store"
)

func tptr(s string) *time.Time {
	if s == "" {
		return nil
	}
	t := db.ParseTime(s)
	if t.IsZero() {
		return nil
	}
	return &t
}

func iptr(i int) *int {
	if i == 0 {
		return nil
	}
	return &i
}

func fptr(f float64) *float64 {
	if f == 0 {
		return nil
	}
	return &f
}

// Export writes all of a user's data as JSON.
func Export(ctx context.Context, st *store.Store, userID string, w io.Writer) error {
	out := CompleteExport{}
	cols, err := st.Collections(ctx, userID)
	if err != nil {
		return err
	}
	colByID := map[string]*store.Collection{}
	for _, c := range cols {
		if c.UserID != userID {
			continue
		}
		colByID[c.ID] = c
		item := CollectionItem{ID: c.ID, Count: c.Count, Name: c.Name, IsDefault: c.System != "",
			Creator: Named{ID: c.UserID, Name: c.OwnerName},
			// Ryot refuses a whole file for a null here
			Collaborators: []Collaborator{}}
		if c.Description != "" {
			item.Description = ptr(c.Description)
		}
		for _, f := range c.Template {
			item.InformationTemplate = append(item.InformationTemplate, TemplateField{Name: f.Name, Lot: ryotField(f.Type)})
		}
		if item.Reviews, err = exportRatings(ctx, st, userID, "collection", c.ID); err != nil {
			return err
		}
		for _, u := range c.Collaborators {
			item.Collaborators = append(item.Collaborators, Collaborator{Collaborator: Named{ID: u}})
		}
		out.Collections = append(out.Collections, item)
	}

	rows, err := st.DB.QueryContext(ctx, `SELECT entity_lot, entity_id FROM user_to_entity WHERE user_id = ? ORDER BY created_on`, userID)
	if err != nil {
		return err
	}
	type ent struct{ lot, id string }
	var ents []ent
	for rows.Next() {
		var e ent
		rows.Scan(&e.lot, &e.id)
		ents = append(ents, e)
	}
	rows.Close()

	for _, e := range ents {
		ratings, err := exportRatings(ctx, st, userID, e.lot, e.id)
		if err != nil {
			return err
		}
		colls, err := exportCollections(ctx, st, userID, e.lot, e.id)
		if err != nil {
			return err
		}
		switch e.lot {
		case "metadata":
			m, err := st.Metadata(ctx, e.id)
			if err != nil {
				continue
			}
			item := MetadataItem{Lot: m.Lot, SourceID: m.SourceTitle, Identifier: m.Identifier, Source: m.Source, Reviews: ratings, Collections: colls,
				Memo: st.Memo(ctx, userID, m.ID)}
			if m.Source == media.Custom {
				item.Details = &media.Details{Lot: m.Lot, Source: m.Source, Identifier: m.Identifier, Title: m.SourceTitle, OriginalTitle: m.OriginalTitle,
					Description: m.Description, PublishYear: m.PublishYear, PublishDate: m.PublishDate, Images: m.Images, FreeCreators: m.FreeCreators, Specifics: m.Specifics}
				genres, err := st.MetadataGenres(ctx, m.ID)
				if err != nil {
					return err
				}
				for _, g := range genres {
					item.Details.Genres = append(item.Details.Genres, g.Name)
				}
			}
			hist, err := st.History(ctx, userID, m.ID)
			if err != nil {
				return err
			}
			for i := len(hist) - 1; i >= 0; i-- {
				x := hist[i]
				s := Seen{State: string(x.State), Progress: ptr(x.Progress), StartedOn: tptr(x.StartedOn), EndedOn: tptr(x.FinishedOn),
					ShowSeasonNumber: iptr(x.Extra.Season), MangaVolumeNumber: iptr(x.Extra.Volume),
					MangaChapterNumber: fptr(x.Extra.Chapter), PodcastEpisodeNumber: iptr(x.Extra.PodcastEpisode),
					Platform: x.Extra.Platform, Completion: x.Extra.Completion, Fields: x.Extra.Fields}
				if m.Lot == media.Show {
					s.ShowEpisodeNumber = iptr(x.Extra.Episode)
				} else if m.Lot == media.Anime {
					s.AnimeEpisodeNumber = iptr(x.Extra.Episode)
				}
				if x.ManualMinutes > 0 {
					s.ManualTimeSpent = ptr(float64(x.ManualMinutes))
				}
				if x.ProviderWatchedOn != "" {
					s.ProvidersConsumedOn = []string{x.ProviderWatchedOn}
				}
				item.SeenHistory = append(item.SeenHistory, s)
			}
			if item.Reviews == nil {
				item.Reviews = []Rating{}
			}
			if item.SeenHistory == nil {
				item.SeenHistory = []Seen{}
			}
			out.Metadata = append(out.Metadata, item)
		case "metadata_group":
			g, err := st.Group(ctx, e.id)
			if err != nil {
				continue
			}
			out.MetadataGroups = append(out.MetadataGroups, GroupItem{Title: g.Title, Lot: g.Lot, Identifier: g.Identifier, Source: g.Source, Reviews: nz(ratings), Collections: colls})
		case "person":
			p, err := st.Person(ctx, e.id)
			if err != nil {
				continue
			}
			out.People = append(out.People, PersonItem{Name: p.Name, Identifier: p.Identifier, Source: p.Source, Reviews: nz(ratings), Collections: colls})
		}
	}
	if out.Records, err = exportRecords(ctx, st, userID); err != nil {
		return err
	}
	enc := json.NewEncoder(w)
	enc.SetIndent("", " ")
	return enc.Encode(out)
}

// Ryot writes the type of a list's field as String, Number, Date, Boolean,
// DateTime or StringArray, and refuses a file with any other word.
func ryotField(t string) string {
	switch t {
	case "number", "date", "boolean":
		return strings.ToUpper(t[:1]) + t[1:]
	}
	return "String"
}

func ourField(t string) string {
	switch t = strings.ToLower(t); t {
	case "number", "date", "boolean":
		return t
	case "datetime", "date_time":
		return "date"
	}
	return "string"
}

func nz(r []Rating) []Rating {
	if r == nil {
		return []Rating{}
	}
	return r
}

func exportRatings(ctx context.Context, st *store.Store, userID, lot, id string) ([]Rating, error) {
	revs, err := st.EntityReviews(ctx, userID, lot, id)
	if err != nil {
		return nil, err
	}
	var out []Rating
	for _, r := range revs {
		if r.UserID != userID {
			continue
		}
		rt := Rating{Rating: r.Rating, ShowSeasonNumber: iptr(r.Extra.Season), MangaChapterNumber: fptr(r.Extra.Chapter),
			PodcastEpisodeNumber: iptr(r.Extra.PodcastEpisode)}
		if r.Extra.Season > 0 {
			rt.ShowEpisodeNumber = iptr(r.Extra.Episode)
		} else {
			rt.AnimeEpisodeNumber = iptr(r.Extra.Episode)
		}
		rv := &Review{Spoiler: ptr(r.IsSpoiler), Date: tptr(r.PostedOn), Visibility: r.Visibility}
		if strings.TrimSpace(r.Text) != "" {
			rv.Text = ptr(r.Text)
		}
		rt.Review = rv
		for _, c := range r.Comments {
			rt.Comments = append(rt.Comments, ReviewComment{ID: c.ID, Text: c.Text, CreatedOn: db.ParseTime(c.PostedOn), User: Named{ID: c.UserID, Name: c.UserName}, LikedBy: []string{}})
		}
		out = append(out, rt)
	}
	return out, nil
}

func exportCollections(ctx context.Context, st *store.Store, userID, lot, id string) ([]CollectionEntity, error) {
	cols, err := st.EntityCollections(ctx, userID, lot, id)
	if err != nil {
		return nil, err
	}
	out := []CollectionEntity{}
	for _, c := range cols {
		if c.UserID != userID {
			continue
		}
		info := map[string]any{}
		var raw, created, updated string
		var rank float64
		st.DB.QueryRowContext(ctx, `SELECT information, rank, created_on, last_updated_on FROM collection_entity WHERE collection_id = ? AND entity_lot = ? AND entity_id = ?`,
			c.ID, lot, id).Scan(&raw, &rank, &created, &updated)
		json.Unmarshal([]byte(raw), &info)
		out = append(out, CollectionEntity{Rank: rank, CollectionID: c.ID, CollectionName: c.Name, CreatedOn: db.ParseTime(created),
			CreatorUserID: userID, LastUpdatedOn: db.ParseTime(updated), Information: info})
	}
	return out, nil
}
