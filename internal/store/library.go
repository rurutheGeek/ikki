package store

import (
	"context"
	"database/sql"
	"errors"
	"slices"

	"github.com/rurutheGeek/ikki/internal/media"
)

// StoreItems are the numbers of the games that came into a user's library
// from a store (steam, gog, epic), also of those taken out again.
func (s *Store) StoreItems(ctx context.Context, userID, shop string) (map[string]bool, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT item FROM store_item WHERE user_id = ? AND store = ?`, userID, shop)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]bool{}
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		out[id] = true
	}
	return out, rows.Err()
}

// OwnFromStore puts a game of a store into the Owned collection, once. A work
// that the user deleted before stays out, and one that is there already stays
// as it is. It reports whether the collection changed.
func (s *Store) OwnFromStore(ctx context.Context, userID, shop, item, metadataID string) (bool, error) {
	owned, err := s.SystemCollection(ctx, userID, "owned")
	if err != nil {
		return false, err
	}
	var skip bool
	if err := s.DB.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM collection_entity WHERE collection_id = ?1 AND entity_lot = 'metadata' AND entity_id = ?2)
		OR EXISTS(SELECT 1 FROM forgotten WHERE user_id = ?3 AND metadata_id = ?2)
			AND NOT EXISTS(SELECT 1 FROM user_to_entity WHERE user_id = ?3 AND entity_lot = 'metadata' AND entity_id = ?2)`,
		owned, metadataID, userID).Scan(&skip); err != nil {
		return false, err
	}
	if !skip {
		if err := s.AddToCollection(ctx, userID, owned, "metadata", metadataID, nil); err != nil {
			return false, err
		}
	}
	_, err = s.DB.ExecContext(ctx, `INSERT OR IGNORE INTO store_item(user_id, store, item, metadata_id) VALUES (?,?,?,?)`, userID, shop, item, metadataID)
	return !skip, err
}

// PickWork chooses among works of a source that are the same thing: the one
// in the user's library, or "" when none is.
func (s *Store) PickWork(ctx context.Context, userID string, src media.Source, lot media.Lot, identifiers []string) (string, error) {
	for _, x := range identifiers {
		var id string
		err := s.DB.QueryRowContext(ctx, `SELECT m.id FROM metadata m JOIN user_to_entity e ON e.entity_lot = 'metadata' AND e.entity_id = m.id AND e.user_id = ?
			WHERE m.source = ? AND m.lot = ? AND m.identifier = ?`, userID, src, lot, x).Scan(&id)
		if err == nil || !errors.Is(err, sql.ErrNoRows) {
			return id, err
		}
	}
	return "", nil
}

// WorkByTitle finds the only work of a kind in a user's library that has
// exactly this title, or answers "".
func (s *Store) WorkByTitle(ctx context.Context, userID string, lot media.Lot, title string) (string, error) {
	if title == "" {
		return "", nil
	}
	rows, err := s.DB.QueryContext(ctx, `SELECT m.id FROM metadata m JOIN user_to_entity e ON e.entity_lot = 'metadata' AND e.entity_id = m.id AND e.user_id = ?1
		WHERE m.lot = ?2 AND (m.title = ?3 COLLATE NOCASE OR m.title_ja = ?3 COLLATE NOCASE) LIMIT 2`, userID, lot, title)
	if err != nil {
		return "", err
	}
	defer rows.Close()
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return "", err
		}
		ids = append(ids, id)
	}
	if ids = slices.Compact(ids); len(ids) != 1 {
		return "", rows.Err()
	}
	return ids[0], rows.Err()
}
