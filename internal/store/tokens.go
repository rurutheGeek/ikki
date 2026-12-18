package store

import (
	"context"
	"time"

	"github.com/rurutheGeek/ikki/internal/auth"
	"github.com/rurutheGeek/ikki/internal/db"
)

type APIToken struct {
	Hash       string
	Name       string
	CreatedOn  string
	LastUsedOn string
}

func (s *Store) CreateAPIToken(ctx context.Context, userID, name string) (string, error) {
	tok, hash := auth.NewToken()
	tok = "ikki_" + tok
	hash = auth.HashToken(tok)
	_, err := s.DB.ExecContext(ctx, `INSERT INTO api_token(token_hash, user_id, name) VALUES (?,?,?)`, hash, userID, name)
	return tok, err
}

func (s *Store) APITokens(ctx context.Context, userID string) ([]APIToken, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT token_hash, name, created_on, coalesce(last_used_on,'') FROM api_token WHERE user_id = ? ORDER BY created_on`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []APIToken
	for rows.Next() {
		var t APIToken
		rows.Scan(&t.Hash, &t.Name, &t.CreatedOn, &t.LastUsedOn)
		out = append(out, t)
	}
	return out, rows.Err()
}

func (s *Store) DeleteAPIToken(ctx context.Context, userID, hash string) error {
	_, err := s.DB.ExecContext(ctx, `DELETE FROM api_token WHERE token_hash = ? AND user_id = ?`, hash, userID)
	return err
}

type AccessLink struct {
	ID        string
	Name      string
	IsRevoked bool
	ExpiresOn string
	TimesUsed int
	CreatedOn string
}

func (s *Store) CreateAccessLink(ctx context.Context, userID, name string, ttl time.Duration) (string, error) {
	tok, hash := auth.NewToken()
	var exp any
	if ttl > 0 {
		exp = db.FormatTime(time.Now().Add(ttl))
	}
	_, err := s.DB.ExecContext(ctx, `INSERT INTO access_link(id, user_id, name, token_hash, expires_on) VALUES (?,?,?,?,?)`,
		db.NewID("acl"), userID, name, hash, exp)
	return tok, err
}

func (s *Store) AccessLinks(ctx context.Context, userID string) ([]AccessLink, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT id, name, is_revoked, coalesce(expires_on,''), times_used, created_on FROM access_link WHERE user_id = ? ORDER BY created_on DESC`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []AccessLink
	for rows.Next() {
		var a AccessLink
		rows.Scan(&a.ID, &a.Name, &a.IsRevoked, &a.ExpiresOn, &a.TimesUsed, &a.CreatedOn)
		out = append(out, a)
	}
	return out, rows.Err()
}

func (s *Store) RevokeAccessLink(ctx context.Context, userID, id string) error {
	_, err := s.DB.ExecContext(ctx, `UPDATE access_link SET is_revoked = 1 WHERE id = ? AND user_id = ?`, id, userID)
	return err
}

// AccessLinkUser returns the owner of a valid share token, or "".
func (s *Store) AccessLinkUser(ctx context.Context, token string) string {
	var uid, id string
	err := s.DB.QueryRowContext(ctx, `SELECT user_id, id FROM access_link WHERE token_hash = ? AND is_revoked = 0
		AND (expires_on IS NULL OR expires_on > ?)`, auth.HashToken(token), db.Now()).Scan(&uid, &id)
	if err != nil {
		return ""
	}
	s.DB.ExecContext(ctx, `UPDATE access_link SET times_used = times_used + 1 WHERE id = ?`, id)
	return uid
}

// UserPublicReviews returns a user's public reviews on works, newest first.
func (s *Store) UserPublicReviews(ctx context.Context, userID string, limit int) ([]ActivityItem, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT `+reviewCols+` FROM review r JOIN user u ON u.id = r.user_id
		WHERE r.user_id = ? AND r.entity_lot = 'metadata' AND r.visibility = 'public' ORDER BY r.posted_on DESC LIMIT ?`, userID, limit)
	if err != nil {
		return nil, err
	}
	var out []ActivityItem
	for rows.Next() {
		r, err := scanReview(rows)
		if err != nil {
			rows.Close()
			return nil, err
		}
		out = append(out, ActivityItem{Review: r})
	}
	rows.Close()
	for i := range out {
		out[i].Metadata, _ = s.Metadata(ctx, out[i].Review.EntityID)
	}
	res := out[:0]
	for _, a := range out {
		if a.Metadata != nil {
			res = append(res, a)
		}
	}
	return res, nil
}
