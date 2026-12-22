package store

import (
	"context"
	"strings"
)

// Memos are private: only ever load the ones of the person asking. Lists that
// are shown to others (the share page) must not call AddMemos.

// Memo returns the user's note about a work, or "".
func (s *Store) Memo(ctx context.Context, userID, metadataID string) string {
	var text string
	s.DB.QueryRowContext(ctx, `SELECT text FROM memo WHERE user_id = ? AND metadata_id = ?`, userID, metadataID).Scan(&text)
	return text
}

// SaveMemo replaces the note. An empty one removes it.
func (s *Store) SaveMemo(ctx context.Context, userID, metadataID, text string) error {
	text = strings.TrimSpace(strings.ReplaceAll(text, "\r\n", "\n"))
	if text == "" {
		_, err := s.DB.ExecContext(ctx, `DELETE FROM memo WHERE user_id = ? AND metadata_id = ?`, userID, metadataID)
		return err
	}
	if _, err := s.DB.ExecContext(ctx, `INSERT INTO memo(user_id, metadata_id, text) VALUES (?,?,?)
		ON CONFLICT(user_id, metadata_id) DO UPDATE SET text = excluded.text, updated_on = strftime('%Y-%m-%dT%H:%M:%fZ','now')`,
		userID, metadataID, text); err != nil {
		return err
	}
	s.TouchUserEntity(ctx, userID, "metadata", metadataID)
	return nil
}

// AddMemos fills in the user's own notes.
func (s *Store) AddMemos(ctx context.Context, userID string, items []UserMediaItem) {
	for i := range items {
		if items[i].Metadata != nil {
			items[i].Memo = s.Memo(ctx, userID, items[i].Metadata.ID)
		}
	}
}
