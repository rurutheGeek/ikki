package store

import (
	"context"
	"encoding/json"
	"math"

	"github.com/rurutheGeek/ikki/internal/db"
	"github.com/rurutheGeek/ikki/internal/media"
)

// SeenExtra records where in a work a consumption is.
type SeenExtra struct {
	Season         int     `json:"season,omitempty"`
	Episode        int     `json:"episode,omitempty"`
	Chapter        float64 `json:"chapter,omitempty"`
	Volume         int     `json:"volume,omitempty"`
	PodcastEpisode int     `json:"podcast_episode,omitempty"`
	Platform       string  `json:"platform,omitempty"`
	Completion     string  `json:"completion,omitempty"` // video game: main | extra | complete
	// Fields are those of a kind that a plugin adds.
	Fields media.Fields `json:"fields,omitempty"`
}

// Equal reports whether two entries say the same.
func (e SeenExtra) Equal(o SeenExtra) bool {
	return e.Fields.Equal(o.Fields) && e.Season == o.Season && e.Episode == o.Episode && e.Chapter == o.Chapter && e.Volume == o.Volume &&
		e.PodcastEpisode == o.PodcastEpisode && e.Platform == o.Platform && e.Completion == o.Completion
}

type Seen struct {
	ID                string          `json:"id"`
	UserID            string          `json:"-"`
	MetadataID        string          `json:"metadata_id"`
	State             media.SeenState `json:"state"`
	Progress          float64         `json:"progress"`
	StartedOn         string          `json:"started_on,omitempty"`
	FinishedOn        string          `json:"finished_on,omitempty"`
	Extra             SeenExtra       `json:"extra"`
	ManualMinutes     int             `json:"manual_time_spent_minutes,omitempty"`
	ProviderWatchedOn string          `json:"provider_watched_on,omitempty"`
	ReviewID          string          `json:"review_id,omitempty"`
	CreatedOn         string          `json:"created_on"`
	LastUpdatedOn     string          `json:"last_updated_on"`
}

const seenCols = `id, user_id, metadata_id, state, progress, coalesce(started_on,''), coalesce(finished_on,''), extra,
	coalesce(manual_time_spent_minutes,0), coalesce(provider_watched_on,''), coalesce(review_id,''), created_on, last_updated_on`

func scanSeen(sc interface{ Scan(...any) error }) (*Seen, error) {
	var x Seen
	var extra string
	if err := sc.Scan(&x.ID, &x.UserID, &x.MetadataID, &x.State, &x.Progress, &x.StartedOn, &x.FinishedOn, &extra,
		&x.ManualMinutes, &x.ProviderWatchedOn, &x.ReviewID, &x.CreatedOn, &x.LastUpdatedOn); err != nil {
		return nil, err
	}
	json.Unmarshal([]byte(extra), &x.Extra)
	return &x, nil
}

// History returns a user's consumptions of a work, newest first.
func (s *Store) History(ctx context.Context, userID, metadataID string) ([]*Seen, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT `+seenCols+` FROM seen WHERE user_id = ? AND metadata_id = ? ORDER BY coalesce(finished_on, started_on, created_on) DESC, created_on DESC`, userID, metadataID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*Seen
	for rows.Next() {
		x, err := scanSeen(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, x)
	}
	return out, rows.Err()
}

func (s *Store) Seen(ctx context.Context, id string) (*Seen, error) {
	return scanSeen(s.DB.QueryRowContext(ctx, `SELECT `+seenCols+` FROM seen WHERE id = ?`, id))
}

// AddSeen records a consumption and keeps the default collections in step.
func (s *Store) AddSeen(ctx context.Context, x Seen) (string, error) {
	if x.ID == "" {
		x.ID = db.NewID("see")
	}
	if x.State == "" {
		x.State = media.InProgress
	}
	if x.State == media.Completed {
		x.Progress = 100
	}
	x.Progress = clampPct(x.Progress)
	x.Extra.Chapter = finite(x.Extra.Chapter)
	extra, _ := json.Marshal(x.Extra)
	_, err := s.DB.ExecContext(ctx, `INSERT INTO seen(id, user_id, metadata_id, state, progress, started_on, finished_on, extra,
		manual_time_spent_minutes, provider_watched_on) VALUES (?,?,?,?,?,?,?,?,?,?)`,
		x.ID, x.UserID, x.MetadataID, x.State, x.Progress, nullStr(x.StartedOn), nullStr(x.FinishedOn), string(extra),
		nullInt(x.ManualMinutes), nullStr(x.ProviderWatchedOn))
	if err != nil {
		return "", err
	}
	s.afterSeenChange(ctx, x.UserID, x.MetadataID)
	return x.ID, nil
}

// UpdateSeen changes state, progress and dates of a consumption.
func (s *Store) UpdateSeen(ctx context.Context, x Seen) error {
	if x.State == media.Completed {
		x.Progress = 100
	}
	x.Progress = clampPct(x.Progress)
	x.Extra.Chapter = finite(x.Extra.Chapter)
	extra, _ := json.Marshal(x.Extra)
	_, err := s.DB.ExecContext(ctx, `UPDATE seen SET state=?, progress=?, started_on=?, finished_on=?, extra=?,
		manual_time_spent_minutes=?, provider_watched_on=?, last_updated_on=? WHERE id=? AND user_id=?`,
		x.State, x.Progress, nullStr(x.StartedOn), nullStr(x.FinishedOn), string(extra), nullInt(x.ManualMinutes),
		nullStr(x.ProviderWatchedOn), db.Now(), x.ID, x.UserID)
	if err != nil {
		return err
	}
	s.afterSeenChange(ctx, x.UserID, x.MetadataID)
	return nil
}

func (s *Store) DeleteSeen(ctx context.Context, userID, id string) error {
	x, err := s.Seen(ctx, id)
	if err != nil || x.UserID != userID {
		return media.ErrNotFound
	}
	if _, err := s.DB.ExecContext(ctx, `DELETE FROM seen WHERE id = ? AND user_id = ?`, id, userID); err != nil {
		return err
	}
	s.afterSeenChange(ctx, userID, x.MetadataID)
	return nil
}

// afterSeenChange moves the work between the In Progress and Completed
// collections and removes it from the Watchlist, as Ryot does.
func (s *Store) afterSeenChange(ctx context.Context, userID, metadataID string) {
	var state string
	err := s.DB.QueryRowContext(ctx, `SELECT state FROM seen WHERE user_id = ? AND metadata_id = ? ORDER BY last_updated_on DESC LIMIT 1`, userID, metadataID).Scan(&state)
	inProgress, _ := s.SystemCollection(ctx, userID, "in_progress")
	completed, _ := s.SystemCollection(ctx, userID, "completed")
	watchlist, _ := s.SystemCollection(ctx, userID, "watchlist")
	if err != nil { // no seen left
		s.RemoveFromCollection(ctx, inProgress, "metadata", metadataID)
		s.RemoveFromCollection(ctx, completed, "metadata", metadataID)
		s.TouchUserEntity(ctx, userID, "metadata", metadataID)
		return
	}
	switch media.SeenState(state) {
	case media.InProgress:
		s.AddToCollection(ctx, userID, inProgress, "metadata", metadataID, nil)
		s.RemoveFromCollection(ctx, completed, "metadata", metadataID)
	case media.Completed:
		s.AddToCollection(ctx, userID, completed, "metadata", metadataID, nil)
		s.RemoveFromCollection(ctx, inProgress, "metadata", metadataID)
	case media.OnAHold, media.Dropped:
		s.RemoveFromCollection(ctx, inProgress, "metadata", metadataID)
	}
	s.RemoveFromCollection(ctx, watchlist, "metadata", metadataID)
	s.TouchUserEntity(ctx, userID, "metadata", metadataID)
}

// TouchUserEntity marks that a user interacted with an entity.
func (s *Store) TouchUserEntity(ctx context.Context, userID, lot, id string) {
	s.DB.ExecContext(ctx, `INSERT INTO user_to_entity(user_id, entity_lot, entity_id) VALUES (?,?,?)
		ON CONFLICT(user_id, entity_lot, entity_id) DO UPDATE SET last_updated_on = excluded.last_updated_on`, userID, lot, id)
	if s.Incomplete == nil || lot != "metadata" {
		return
	}
	var partial bool
	s.DB.QueryRowContext(ctx, `SELECT is_partial = 1 AND source <> 'custom' FROM metadata WHERE id = ?`, id).Scan(&partial)
	if partial {
		s.Incomplete()
	}
}

// InLibrary reports whether the work is in a user's media lists.
func (s *Store) InLibrary(ctx context.Context, userID, metadataID string) bool {
	var ok bool
	s.DB.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM user_to_entity WHERE user_id = ? AND entity_lot = 'metadata' AND entity_id = ?)`,
		userID, metadataID).Scan(&ok)
	return ok
}

// ForgetMetadata takes a work out of a user's library: their history and
// reviews of it, and its place in their collections. What other people
// recorded stays. A work the user made by hand is deleted when nobody else
// recorded anything about it.
func (s *Store) ForgetMetadata(ctx context.Context, userID, metadataID string) error {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	res, err := tx.ExecContext(ctx, `DELETE FROM user_to_entity WHERE user_id = ? AND entity_lot = 'metadata' AND entity_id = ?`, userID, metadataID)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return media.ErrNotFound
	}
	for _, q := range []string{
		`DELETE FROM seen WHERE user_id = ? AND metadata_id = ?`,
		`DELETE FROM memo WHERE user_id = ? AND metadata_id = ?`,
		`DELETE FROM review WHERE user_id = ? AND entity_lot = 'metadata' AND entity_id = ?`,
		`DELETE FROM collection_entity WHERE collection_id IN (SELECT id FROM collection WHERE user_id = ?) AND entity_lot = 'metadata' AND entity_id = ?`,
		`DELETE FROM metadata WHERE source = 'custom' AND created_by_user_id = ? AND id = ?
			AND NOT EXISTS (SELECT 1 FROM user_to_entity WHERE entity_lot = 'metadata' AND entity_id = metadata.id)
			AND NOT EXISTS (SELECT 1 FROM seen WHERE metadata_id = metadata.id)
			AND NOT EXISTS (SELECT 1 FROM memo WHERE metadata_id = metadata.id)
			AND NOT EXISTS (SELECT 1 FROM review WHERE entity_lot = 'metadata' AND entity_id = metadata.id)
			AND NOT EXISTS (SELECT 1 FROM collection_entity WHERE entity_lot = 'metadata' AND entity_id = metadata.id)`,
	} {
		if _, err := tx.ExecContext(ctx, q, userID, metadataID); err != nil {
			return err
		}
	}
	// integrations do not bring it back
	if _, err := tx.ExecContext(ctx, `INSERT OR REPLACE INTO forgotten(user_id, metadata_id) SELECT ?, id FROM metadata WHERE id = ?`, userID, metadataID); err != nil {
		return err
	}
	return tx.Commit()
}

// ProgressFor computes percent progress from where the user is in a work.
func ProgressFor(m *Metadata, e SeenExtra) float64 {
	sp := m.Specifics
	switch m.Lot {
	case media.Anime:
		if sp.Episodes > 0 && e.Episode > 0 {
			return pct(float64(e.Episode), float64(sp.Episodes))
		}
	case media.Manga:
		if media.Unfinished(m.ProductionStatus) {
			return 0 // what is out is not the length of the work
		}
		if sp.Chapters > 0 && e.Chapter > 0 {
			return pct(e.Chapter, sp.Chapters)
		}
		if sp.Volumes > 0 && e.Volume > 0 {
			return pct(float64(e.Volume), float64(sp.Volumes))
		}
	case media.Show:
		total, done := 0, 0
		for _, season := range sp.Seasons {
			if season.Number == 0 && e.Season != 0 {
				continue // specials are not part of the main run
			}
			for _, ep := range season.Episodes {
				total++
				if season.Number < e.Season || (season.Number == e.Season && ep.Number <= e.Episode) {
					done++
				}
			}
		}
		if total > 0 && e.Season > 0 {
			return pct(float64(done), float64(total))
		}
	case media.Podcast:
		n := sp.TotalPodcastEpisodes
		if n == 0 {
			n = len(sp.PodcastEpisodes)
		}
		if n > 0 && e.PodcastEpisode > 0 {
			return pct(float64(e.PodcastEpisode), float64(n))
		}
	}
	return 0
}

func pct(a, b float64) float64 {
	return math.Max(0, math.Min(100, math.Round(a/b*1000)/10))
}

// Trackers returns users who interacted with a work.
func (s *Store) Trackers(ctx context.Context, metadataID string) []string {
	rows, err := s.DB.QueryContext(ctx, `SELECT user_id FROM user_to_entity WHERE entity_lot = 'metadata' AND entity_id = ?`, metadataID)
	if err != nil {
		return nil
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var u string
		rows.Scan(&u)
		out = append(out, u)
	}
	return out
}

// finite turns NaN and infinities (from files or webhooks) into 0, so they
// never reach the database or JSON.
func finite(f float64) float64 {
	if math.IsNaN(f) || math.IsInf(f, 0) {
		return 0
	}
	return f
}

func clampPct(f float64) float64 { return math.Max(0, math.Min(100, finite(f))) }
