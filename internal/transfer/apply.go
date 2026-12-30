package transfer

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"slices"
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
	Records  int      `json:"records,omitempty"` // of plugins
	Failed   []string `json:"failed,omitempty"`
	NoPlugin []string `json:"no_plugin,omitempty"` // lists that were left out, because no plugin wants them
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
		if id == "" {
			continue
		}
		res.Reviews += applyRatings(ctx, st, userID, "collection", id, c.Reviews)
		old, err := st.Collection(ctx, id)
		if err != nil {
			continue
		}
		// what the list says here stays
		changed := false
		if len(old.Template) == 0 && len(c.InformationTemplate) > 0 {
			old.Template, changed = nil, true
			for _, f := range c.InformationTemplate {
				old.Template = append(old.Template, store.InformationField{Name: f.Name, Type: ourField(f.Lot)})
			}
		}
		if old.Description == "" && c.Description != nil && *c.Description != "" {
			old.Description, changed = *c.Description, true
		}
		if changed {
			st.SaveCollection(ctx, userID, *old)
		}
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
		if m.Source == media.Custom && m.Details != nil {
			if err := ensureCustom(ctx, st, userID, title, m); err != nil {
				res.Failed = append(res.Failed, fmt.Sprintf("%s: %v", title, err))
				continue
			}
		}
		mid, err := st.EnsurePartial(ctx, media.SearchItem{Lot: m.Lot, Source: m.Source, Identifier: m.Identifier, Title: title})
		if err != nil {
			res.Failed = append(res.Failed, fmt.Sprintf("%s: %v", title, err))
			continue
		}
		res.Metadata++
		st.TouchUserEntity(ctx, userID, "metadata", mid)
		known, err := knownSeen(ctx, st.DB, userID, mid)
		if err != nil {
			return res, err
		}
		written := ""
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
				x.ManualMinutes = int(math.Round(*s.ManualTimeSpent))
			}
			if len(s.ProvidersConsumedOn) > 0 {
				x.ProviderWatchedOn = strings.Join(s.ProvidersConsumedOn, ", ")
			}
			x.Extra.Platform, x.Extra.Completion = s.Platform, s.Completion
			x.Extra.Fields = media.CleanFields(m.Lot, true, s.Fields)
			if k := seenKey(x); known[k] > 0 {
				known[k]--
				continue
			}
			// the current entry is the one written last, and times are kept to the millisecond
			for db.Now() == written {
				time.Sleep(100 * time.Microsecond)
			}
			if _, err := st.AddSeen(ctx, x); err == nil {
				res.Seen++
			}
			written = db.Now()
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
	return res, applyRecords(ctx, st, userID, in, &res)
}

// ensureCustom creates a work that somebody entered by hand on another server.
// One that is here already stays as it is.
func ensureCustom(ctx context.Context, st *store.Store, userID, title string, m MetadataItem) error {
	if _, err := st.MetadataBySource(ctx, media.Custom, m.Lot, m.Identifier); err == nil {
		return nil
	}
	d := *m.Details
	d.Lot, d.Identifier = m.Lot, m.Identifier
	d.People, d.Groups, d.Suggestions, d.ExternalIDs = nil, nil, nil, nil
	if d.Title == "" {
		d.Title = title
	}
	d.Images = slices.DeleteFunc(slices.Clone(d.Images), func(x string) bool {
		return !strings.HasPrefix(x, "https://") && !strings.HasPrefix(x, "http://")
	})
	_, err := st.CreateCustom(ctx, userID, d)
	return err
}

// knownSeen counts the history a user already has of a work, so that importing
// the same file again adds nothing. Several entries of one day can be alike: a
// season watched in one go, or something read twice.
func knownSeen(ctx context.Context, d *sql.DB, userID, mid string) (map[string]int, error) {
	rows, err := d.QueryContext(ctx, `SELECT state, coalesce(started_on,''), coalesce(finished_on,''), extra FROM seen WHERE user_id = ? AND metadata_id = ?`, userID, mid)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]int{}
	for rows.Next() {
		var x store.Seen
		var extra string
		if err := rows.Scan(&x.State, &x.StartedOn, &x.FinishedOn, &extra); err != nil {
			return nil, err
		}
		json.Unmarshal([]byte(extra), &x.Extra)
		out[seenKey(x)]++
	}
	return out, rows.Err()
}

// seenKey is what makes two entries the same. How far somebody is counts only
// for what is finished: they may have gone on since the file was written. The
// platform and the completion do not count, because older files lack them, and neither do the
// fields of a kind of a plugin, which are filled in later at times.
func seenKey(x store.Seen) string {
	key := fmt.Sprint(x.State, "|", db.ParseTime(x.StartedOn).Unix(), "|", db.ParseTime(x.FinishedOn).Unix())
	if e := x.Extra; x.State == media.Completed {
		key += fmt.Sprint("|", e.Season, "|", e.Episode, "|", e.Volume, "|", e.Chapter, "|", e.PodcastEpisode)
	}
	return key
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
