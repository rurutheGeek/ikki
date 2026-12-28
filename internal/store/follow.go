package store

import (
	"context"
	"database/sql"
	"time"

	"github.com/rurutheGeek/ikki/internal/db"
)

// A user follows a person or a company by having them in the Monitoring list.
const followed = ` FROM collection_entity ce JOIN collection c ON c.id = ce.collection_id AND c.system_name = 'monitoring'
	WHERE ce.entity_lot = 'person'`

// Follow starts or stops following a person.
func (s *Store) Follow(ctx context.Context, userID, personID string, on bool) error {
	list, err := s.SystemCollection(ctx, userID, "monitoring")
	if err != nil {
		return err
	}
	if !on {
		return s.RemoveFromCollection(ctx, list, "person", personID)
	}
	if _, err := s.Person(ctx, personID); err != nil {
		return err
	}
	return s.AddToCollection(ctx, userID, list, "person", personID, nil)
}

// Follows reports whether a user follows a person.
func (s *Store) Follows(ctx context.Context, userID, personID string) (on bool) {
	s.DB.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1`+followed+` AND c.user_id = ? AND ce.entity_id = ?)`, userID, personID).Scan(&on)
	return on
}

// Following lists whom a user follows, the newest first.
func (s *Store) Following(ctx context.Context, userID string) ([]*Person, error) {
	ids, err := s.strings(ctx, `SELECT ce.entity_id`+followed+` AND c.user_id = ? ORDER BY ce.rank DESC`, userID)
	if err != nil {
		return nil, err
	}
	var out []*Person
	for _, id := range ids {
		if p, err := s.Person(ctx, id); err == nil {
			out = append(out, p)
		}
	}
	return out, nil
}

// Followers lists who follows a person.
func (s *Store) Followers(ctx context.Context, personID string) ([]string, error) {
	return s.strings(ctx, `SELECT c.user_id`+followed+` AND ce.entity_id = ? ORDER BY c.user_id`, personID)
}

// WorksDue lists the followed people whose works were not looked at for the
// given time, those never looked at first. It forgets what was known about
// people nobody follows any more: when somebody does again, that starts anew.
func (s *Store) WorksDue(ctx context.Context, age time.Duration) ([]string, error) {
	const gone = `works_checked_on IS NOT NULL AND id NOT IN (SELECT ce.entity_id` + followed + `)`
	var some bool
	if err := s.DB.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM person WHERE `+gone+`)`).Scan(&some); err != nil {
		return nil, err
	}
	if some {
		if _, err := s.DB.ExecContext(ctx, `DELETE FROM person_new_work WHERE person_id IN (SELECT id FROM person WHERE `+gone+`)`); err != nil {
			return nil, err
		}
		if _, err := s.DB.ExecContext(ctx, `UPDATE person SET works_checked_on = NULL WHERE `+gone); err != nil {
			return nil, err
		}
	}
	return s.strings(ctx, `SELECT p.id FROM person p WHERE p.id IN (SELECT ce.entity_id`+followed+`)
		AND (p.works_checked_on IS NULL OR p.works_checked_on < ?) ORDER BY p.works_checked_on, p.id`, db.FormatTime(time.Now().Add(-age)))
}

// NewWork is a work of somebody followed. Release is as exact as the source
// is; Known is false for a source that gives no dates.
type NewWork struct {
	MetadataID, Release string
	Known               bool
}

// SaveNewWorks keeps the new works of a person and returns those that were not
// there before. The first time there is nothing to compare with, so none are.
func (s *Store) SaveNewWorks(ctx context.Context, personID string, works []NewWork) ([]NewWork, error) {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	var first bool
	if err := tx.QueryRowContext(ctx, `SELECT works_checked_on IS NULL FROM person WHERE id = ?`, personID).Scan(&first); err != nil {
		return nil, err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE person_new_work SET release = NULL WHERE person_id = ?`, personID); err != nil {
		return nil, err
	}
	var added []NewWork
	for _, w := range works {
		release := sql.NullString{String: w.Release, Valid: w.Known}
		res, err := tx.ExecContext(ctx, `UPDATE person_new_work SET release = ? WHERE person_id = ? AND metadata_id = ?`, release, personID, w.MetadataID)
		if err != nil {
			return nil, err
		}
		if n, _ := res.RowsAffected(); n > 0 {
			continue
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO person_new_work(person_id, metadata_id, release) VALUES (?,?,?)`, personID, w.MetadataID, release); err != nil {
			return nil, err
		}
		if !first {
			added = append(added, w)
		}
	}
	if _, err := tx.ExecContext(ctx, `UPDATE person SET works_checked_on = ? WHERE id = ?`, db.Now(), personID); err != nil {
		return nil, err
	}
	return added, tx.Commit()
}

// ComingWork is a work to come of somebody a user follows.
type ComingWork struct {
	Metadata *Metadata
	Release  string // "" when the day is not known
}

// ComingWorks lists the works to come of those a user follows, the next one
// first; those of a year or a month come after the days in it.
func (s *Store) ComingWorks(ctx context.Context, userID string, limit int) ([]ComingWork, error) {
	today := time.Now().Format("2006-01-02")
	rows, err := s.DB.QueryContext(ctx, `SELECT n.metadata_id, max(n.release) AS day FROM person_new_work n
		WHERE n.person_id IN (SELECT ce.entity_id`+followed+` AND c.user_id = ?)
			AND (n.release = '' OR n.release >= substr(?, 1, length(n.release)))
		GROUP BY n.metadata_id ORDER BY day || substr('9999-99-99', length(day) + 1), n.metadata_id LIMIT ?`, userID, today, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []ComingWork
	var ids []string
	for rows.Next() {
		var w ComingWork
		var id string
		if err := rows.Scan(&id, &w.Release); err != nil {
			return nil, err
		}
		ids = append(ids, id)
		out = append(out, w)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	rows.Close()
	ms, err := s.MetadataMany(ctx, ids)
	if err != nil {
		return nil, err
	}
	byID := map[string]*Metadata{}
	for _, m := range ms {
		byID[m.ID] = m
	}
	kept := out[:0]
	for i, w := range out {
		if w.Metadata = byID[ids[i]]; w.Metadata != nil {
			kept = append(kept, w)
		}
	}
	return kept, nil
}

// Told reports whether a user already has a notification of this kind about something.
func (s *Store) Told(ctx context.Context, userID, kind, entityID string) (yes bool) {
	s.DB.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM notification WHERE user_id = ? AND lot = ? AND entity_id = ?)`, userID, kind, entityID).Scan(&yes)
	return yes
}

// strings runs a query for one column of text.
func (s *Store) strings(ctx context.Context, q string, args ...any) ([]string, error) {
	rows, err := s.DB.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var x string
		if err := rows.Scan(&x); err != nil {
			return nil, err
		}
		out = append(out, x)
	}
	return out, rows.Err()
}
