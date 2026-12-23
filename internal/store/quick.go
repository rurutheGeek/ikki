package store

import (
	"context"
	"encoding/json"
)

// CardMarks is what one work's card shows for a user, by the same rules as
// UserMedia.
func (s *Store) CardMarks(ctx context.Context, userID, metadataID string) (UserMediaItem, error) {
	var it UserMediaItem
	if x := s.LatestSeen(ctx, userID, metadataID); x != nil {
		it.State, it.Progress, it.Position, it.Minutes = string(x.State), x.Progress, x.Extra, x.ManualMinutes
	}
	s.DB.QueryRowContext(ctx, `SELECT rating FROM review WHERE user_id = ? AND entity_lot = 'metadata' AND entity_id = ? AND rating IS NOT NULL
		ORDER BY posted_on DESC LIMIT 1`, userID, metadataID).Scan(&it.Rating)
	it.Memo = s.Memo(ctx, userID, metadataID)
	items := []UserMediaItem{it}
	err := s.addListTags(ctx, userID, []string{metadataID}, items)
	return items[0], err
}

// RatedReview returns the user's review whose rating the cards show, else their
// latest review of the work, else nil.
func (s *Store) RatedReview(ctx context.Context, userID, metadataID string) (*Review, error) {
	reviews, err := s.EntityReviews(ctx, userID, "metadata", metadataID)
	if err != nil {
		return nil, err
	}
	var latest, rated *Review
	for _, r := range reviews {
		if r.UserID != userID {
			continue
		}
		if latest == nil || r.PostedOn > latest.PostedOn {
			latest = r
		}
		if r.Rating != nil && (rated == nil || r.PostedOn > rated.PostedOn) {
			rated = r
		}
	}
	if rated != nil {
		return rated, nil
	}
	return latest, nil
}

// ListEntry reports whether the work is in a collection, with what was noted
// about it there.
func (s *Store) ListEntry(ctx context.Context, collectionID, metadataID string) (map[string]string, bool) {
	var raw string
	if err := s.DB.QueryRowContext(ctx, `SELECT information FROM collection_entity WHERE collection_id = ? AND entity_lot = 'metadata' AND entity_id = ?`,
		collectionID, metadataID).Scan(&raw); err != nil {
		return nil, false
	}
	info := map[string]string{}
	json.Unmarshal([]byte(raw), &info)
	return info, true
}

// Untrack takes a work out of the user's library when nothing of theirs is left
// on it. It undoes the side effect of an action that was taken back.
func (s *Store) Untrack(ctx context.Context, userID, metadataID string) error {
	_, err := s.DB.ExecContext(ctx, `DELETE FROM user_to_entity WHERE user_id = ?1 AND entity_lot = 'metadata' AND entity_id = ?2
		AND NOT EXISTS (SELECT 1 FROM seen WHERE user_id = ?1 AND metadata_id = ?2)
		AND NOT EXISTS (SELECT 1 FROM memo WHERE user_id = ?1 AND metadata_id = ?2)
		AND NOT EXISTS (SELECT 1 FROM review WHERE user_id = ?1 AND entity_lot = 'metadata' AND entity_id = ?2)
		AND NOT EXISTS (SELECT 1 FROM collection_entity e JOIN collection c ON c.id = e.collection_id
			WHERE c.user_id = ?1 AND e.entity_lot = 'metadata' AND e.entity_id = ?2)`, userID, metadataID)
	return err
}
