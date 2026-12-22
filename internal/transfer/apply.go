package transfer

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/rurutheGeek/ikki/internal/db"
	"github.com/rurutheGeek/ikki/internal/media"
	"github.com/rurutheGeek/ikki/internal/store"
)

// Result counts what an import did.
type Result struct {
	Metadata int      `json:"metadata"`
	Seen     int      `json:"seen"`
	Reviews  int      `json:"reviews"`
	Failed   []string `json:"failed,omitempty"`
}

func dateStr(t *time.Time) string {
	if t == nil || t.IsZero() {
		return ""
	}
	return db.FormatTime(*t)
}

// Apply writes an export into a user's data. Existing history is kept;
// items already present are matched by source, kind and identifier.
func Apply(ctx context.Context, st *store.Store, userID string, in CompleteExport) (Result, error) {
	var res Result
	colIDs := map[string]string{}
	cols, err := st.Collections(ctx, userID)
	if err != nil {
		return res, err
	}
	for _, c := range cols {
		if c.UserID == userID {
			colIDs[strings.ToLower(c.Name)] = c.ID
		}
	}
	collectionID := func(name string) string {
		if name == "" {
			return ""
		}
		if id, ok := colIDs[strings.ToLower(name)]; ok {
			return id
		}
		id, err := st.SaveCollection(ctx, userID, store.Collection{Name: name})
		if err != nil {
			return ""
		}
		colIDs[strings.ToLower(name)] = id
		return id
	}
	for _, c := range in.Collections {
		id := collectionID(c.Name)
		if id == "" || len(c.InformationTemplate) == 0 {
			continue
		}
		old, err := st.Collection(ctx, id)
		if err != nil || len(old.Template) > 0 {
			continue
		}
		old.Template = nil
		for _, f := range c.InformationTemplate {
			old.Template = append(old.Template, store.InformationField{Name: f.Name, Type: f.Lot})
		}
		if c.Description != nil {
			old.Description = *c.Description
		}
		st.SaveCollection(ctx, userID, *old)
	}

	for _, m := range in.Metadata {
		if ctx.Err() != nil {
			return res, ctx.Err()
		}
		if _, ok := media.ParseLot(string(m.Lot)); !ok || m.Identifier == "" {
			res.Failed = append(res.Failed, fmt.Sprintf("%s: unknown kind %q", m.SourceID, m.Lot))
			continue
		}
		title := m.SourceID
		if title == "" {
			title = m.Identifier
		}
		mid, err := st.EnsurePartial(ctx, media.SearchItem{Lot: m.Lot, Source: m.Source, Identifier: m.Identifier, Title: title})
		if err != nil {
			res.Failed = append(res.Failed, fmt.Sprintf("%s: %v", title, err))
			continue
		}
		res.Metadata++
		st.TouchUserEntity(ctx, userID, "metadata", mid)
		for _, s := range m.SeenHistory {
			x := store.Seen{UserID: userID, MetadataID: mid, State: media.SeenState(s.State), StartedOn: dateStr(s.StartedOn), FinishedOn: dateStr(s.EndedOn)}
			if x.State == "" {
				x.State = media.Completed
			}
			if s.Progress != nil {
				x.Progress = *s.Progress
			}
			if s.ShowSeasonNumber != nil {
				x.Extra.Season = *s.ShowSeasonNumber
			}
			if s.ShowEpisodeNumber != nil {
				x.Extra.Episode = *s.ShowEpisodeNumber
			}
			if s.AnimeEpisodeNumber != nil {
				x.Extra.Episode = *s.AnimeEpisodeNumber
			}
			if s.MangaVolumeNumber != nil {
				x.Extra.Volume = *s.MangaVolumeNumber
			}
			if s.MangaChapterNumber != nil {
				x.Extra.Chapter = *s.MangaChapterNumber
			}
			if s.PodcastEpisodeNumber != nil {
				x.Extra.PodcastEpisode = *s.PodcastEpisodeNumber
			}
			if s.ManualTimeSpent != nil {
				x.ManualMinutes = int(*s.ManualTimeSpent)
			}
			if len(s.ProvidersConsumedOn) > 0 {
				x.ProviderWatchedOn = strings.Join(s.ProvidersConsumedOn, ", ")
			}
			if dupSeen(ctx, st.DB, userID, mid, x) {
				continue
			}
			if _, err := st.AddSeen(ctx, x); err == nil {
				res.Seen++
			}
		}
		// a note written here wins over an imported one
		if m.Memo != "" && st.Memo(ctx, userID, mid) == "" {
			if err := st.SaveMemo(ctx, userID, mid, m.Memo); err != nil {
				res.Failed = append(res.Failed, fmt.Sprintf("%s: %v", title, err))
			}
		}
		res.Reviews += applyRatings(ctx, st, userID, "metadata", mid, m.Reviews)
		applyCollections(ctx, st, userID, "metadata", mid, m.Collections, collectionID)
	}
	for _, g := range in.MetadataGroups {
		gid, err := ensureGroup(ctx, st.DB, g)
		if err != nil {
			res.Failed = append(res.Failed, fmt.Sprintf("%s: %v", g.Title, err))
			continue
		}
		st.TouchUserEntity(ctx, userID, "metadata_group", gid)
		res.Reviews += applyRatings(ctx, st, userID, "metadata_group", gid, g.Reviews)
		applyCollections(ctx, st, userID, "metadata_group", gid, g.Collections, collectionID)
	}
	for _, p := range in.People {
		pid, err := ensurePerson(ctx, st.DB, p)
		if err != nil {
			res.Failed = append(res.Failed, fmt.Sprintf("%s: %v", p.Name, err))
			continue
		}
		st.TouchUserEntity(ctx, userID, "person", pid)
		res.Reviews += applyRatings(ctx, st, userID, "person", pid, p.Reviews)
		applyCollections(ctx, st, userID, "person", pid, p.Collections, collectionID)
	}
	return res, nil
}

func dupSeen(ctx context.Context, d *sql.DB, userID, mid string, x store.Seen) bool {
	var n int
	d.QueryRowContext(ctx, `SELECT count(*) FROM seen WHERE user_id = ? AND metadata_id = ? AND state = ?
		AND coalesce(started_on,'') = ? AND coalesce(finished_on,'') = ?`, userID, mid, x.State, x.StartedOn, x.FinishedOn).Scan(&n)
	return n > 0
}

func applyRatings(ctx context.Context, st *store.Store, userID, lot, id string, rs []Rating) int {
	n := 0
	for _, r := range rs {
		rv := store.Review{UserID: userID, EntityLot: lot, EntityID: id, Rating: r.Rating, Visibility: "public"}
		if r.Review != nil {
			if r.Review.Text != nil {
				rv.Text = *r.Review.Text
			}
			if r.Review.Spoiler != nil {
				rv.IsSpoiler = *r.Review.Spoiler
			}
			if r.Review.Visibility != "" {
				rv.Visibility = strings.ToLower(r.Review.Visibility)
			}
		}
		if r.ShowSeasonNumber != nil {
			rv.Extra.Season = *r.ShowSeasonNumber
		}
		if r.ShowEpisodeNumber != nil {
			rv.Extra.Episode = *r.ShowEpisodeNumber
		}
		if r.AnimeEpisodeNumber != nil {
			rv.Extra.Episode = *r.AnimeEpisodeNumber
		}
		if r.MangaChapterNumber != nil {
			rv.Extra.Chapter = *r.MangaChapterNumber
		}
		if r.PodcastEpisodeNumber != nil {
			rv.Extra.PodcastEpisode = *r.PodcastEpisodeNumber
		}
		if rv.Rating == nil && strings.TrimSpace(rv.Text) == "" {
			continue
		}
		var exists int
		st.DB.QueryRowContext(ctx, `SELECT count(*) FROM review WHERE user_id = ? AND entity_lot = ? AND entity_id = ? AND coalesce(text,'') = ? AND coalesce(rating,-1) = ?`,
			userID, lot, id, strings.TrimSpace(rv.Text), ratingOr(rv.Rating)).Scan(&exists)
		if exists > 0 {
			continue
		}
		rid, err := st.SaveReview(ctx, rv)
		if err != nil {
			continue
		}
		if r.Review != nil && r.Review.Date != nil {
			st.DB.ExecContext(ctx, `UPDATE review SET posted_on = ?, updated_on = ? WHERE id = ?`, db.FormatTime(*r.Review.Date), db.FormatTime(*r.Review.Date), rid)
		}
		n++
	}
	return n
}

func ratingOr(r *float64) float64 {
	if r == nil {
		return -1
	}
	return *r
}

func applyCollections(ctx context.Context, st *store.Store, userID, lot, id string, cs []CollectionEntity, collectionID func(string) string) {
	for _, c := range cs {
		cid := collectionID(c.CollectionName)
		if cid == "" {
			continue
		}
		info := map[string]string{}
		for k, v := range c.Information {
			info[k] = fmt.Sprint(v)
		}
		st.AddToCollection(ctx, userID, cid, lot, id, info)
	}
}

func ensureGroup(ctx context.Context, d *sql.DB, g GroupItem) (string, error) {
	var id string
	err := d.QueryRowContext(ctx, `SELECT id FROM metadata_group WHERE source = ? AND lot = ? AND identifier = ?`, g.Source, g.Lot, g.Identifier).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		id = db.NewID("grp")
		_, err = d.ExecContext(ctx, `INSERT INTO metadata_group(id, lot, source, identifier, title) VALUES (?,?,?,?,?)`, id, g.Lot, g.Source, g.Identifier, g.Title)
	}
	return id, err
}

func ensurePerson(ctx context.Context, d *sql.DB, p PersonItem) (string, error) {
	var id string
	err := d.QueryRowContext(ctx, `SELECT id FROM person WHERE source = ? AND identifier = ?`, p.Source, p.Identifier).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		id = db.NewID("per")
		_, err = d.ExecContext(ctx, `INSERT INTO person(id, source, identifier, name) VALUES (?,?,?,?)`, id, p.Source, p.Identifier, p.Name)
	}
	return id, err
}
