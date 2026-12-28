package store

import (
	"context"
	"time"

	"github.com/rurutheGeek/ikki/internal/db"
	"github.com/rurutheGeek/ikki/internal/media"
)

// ReleasedDue lists the anime, manga and shows in libraries that may go on and
// were not checked for the given time, the longest ago first. A manga whose
// volumes are unknown is checked once even when it is finished.
func (s *Store) ReleasedDue(ctx context.Context, age time.Duration) ([]string, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT m.id, coalesce(m.production_status,''), m.released_checked_on IS NULL AND m.lot = 'manga'
			AND coalesce(json_extract(m.specifics, '$.volumes'), 0) = 0
		FROM metadata m WHERE m.lot IN ('anime','manga','show') AND m.source <> 'custom' AND m.is_partial = 0
			AND (m.released_checked_on IS NULL OR m.released_checked_on < ?)
			AND EXISTS (SELECT 1 FROM user_to_entity ue WHERE ue.entity_id = m.id AND ue.entity_lot = 'metadata')
		ORDER BY m.released_checked_on, m.id`, db.FormatTime(time.Now().Add(-age)))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var ids []string
	for rows.Next() {
		var id, status string
		var unknown bool
		if err := rows.Scan(&id, &status, &unknown); err != nil {
			return nil, err
		}
		if unknown || media.Continues(status) {
			ids = append(ids, id)
		}
	}
	return ids, rows.Err()
}

// ReleasedChecked notes that a work was asked how much of it is out.
func (s *Store) ReleasedChecked(ctx context.Context, id string) error {
	_, err := s.DB.ExecContext(ctx, `UPDATE metadata SET released_checked_on = ? WHERE id = ?`, db.Now(), id)
	return err
}
