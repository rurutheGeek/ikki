package store

import (
	"context"
	"database/sql"
	"errors"

	"github.com/rurutheGeek/ikki/internal/translate"
)

const settingTranslation = "translation"

// Setting reads a server-wide setting; "" when unset.
func (s *Store) Setting(ctx context.Context, key string) (string, error) {
	var v string
	err := s.DB.QueryRowContext(ctx, `SELECT value FROM app_setting WHERE key = ?`, key).Scan(&v)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	return v, err
}

func (s *Store) SetSetting(ctx context.Context, key, value string) error {
	_, err := s.DB.ExecContext(ctx, `INSERT INTO app_setting(key, value) VALUES (?, ?)
		ON CONFLICT(key) DO UPDATE SET value = excluded.value`, key, value)
	return err
}

// TranslationEnabled is the switch on the translation settings page.
func (s *Store) TranslationEnabled(ctx context.Context) (bool, error) {
	v, err := s.Setting(ctx, settingTranslation)
	return v == "on", err
}

func (s *Store) SetTranslationEnabled(ctx context.Context, on bool) error {
	v := "off"
	if on {
		v = "on"
	}
	return s.SetSetting(ctx, settingTranslation, v)
}

// pendingWhere selects full works whose description has no translation for
// lang (?1) yet, or whose description changed since.
const pendingWhere = ` FROM metadata m
	LEFT JOIN metadata_translation t ON t.metadata_id = m.id AND t.lang = ?
	WHERE m.is_partial = 0 AND m.description IS NOT NULL AND m.description <> ''
	  AND (t.metadata_id IS NULL OR t.source <> m.description)`

// PendingTranslations returns up to limit descriptions to translate, works
// that someone tracks first, and how many are waiting in all.
func (s *Store) PendingTranslations(ctx context.Context, lang string, limit int) ([]translate.Pending, int, error) {
	var total int
	if err := s.DB.QueryRowContext(ctx, `SELECT count(*)`+pendingWhere, lang).Scan(&total); err != nil {
		return nil, 0, err
	}
	rows, err := s.DB.QueryContext(ctx, `SELECT m.id, m.description`+pendingWhere+`
		ORDER BY EXISTS (SELECT 1 FROM user_to_entity u WHERE u.entity_id = m.id) DESC, m.last_updated_on DESC
		LIMIT ?`, lang, limit)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	var out []translate.Pending
	for rows.Next() {
		var p translate.Pending
		if err := rows.Scan(&p.ID, &p.Text); err != nil {
			return nil, 0, err
		}
		out = append(out, p)
	}
	return out, total, rows.Err()
}

func (s *Store) SaveTranslation(ctx context.Context, id, lang, source, text string) error {
	_, err := s.DB.ExecContext(ctx, `INSERT INTO metadata_translation(metadata_id, lang, source, description) VALUES (?, ?, ?, ?)
		ON CONFLICT(metadata_id, lang) DO UPDATE SET source = excluded.source, description = excluded.description,
		created_on = strftime('%Y-%m-%dT%H:%M:%fZ','now')`, id, lang, source, text)
	return err
}

// Translation returns the stored translation of a work's current
// description, or "" when there is none (or none was needed).
func (s *Store) Translation(ctx context.Context, id, lang string) (string, error) {
	var v string
	err := s.DB.QueryRowContext(ctx, `SELECT t.description FROM metadata_translation t
		JOIN metadata m ON m.id = t.metadata_id
		WHERE t.metadata_id = ? AND t.lang = ? AND t.source = m.description`, id, lang).Scan(&v)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	return v, err
}

// TranslatedCount is how many descriptions have a current translation.
func (s *Store) TranslatedCount(ctx context.Context, lang string) (int, error) {
	var n int
	err := s.DB.QueryRowContext(ctx, `SELECT count(*) FROM metadata_translation t JOIN metadata m ON m.id = t.metadata_id
		WHERE t.lang = ? AND t.source = m.description AND t.description <> ''`, lang).Scan(&n)
	return n, err
}
