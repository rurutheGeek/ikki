package store

import (
	"context"
	"database/sql"
	"errors"
)

// TOTP returns a user's authenticator secret; secret is "" when there is none,
// and confirmed is false while it is being set up.
func (s *Store) TOTP(ctx context.Context, userID string) (secret string, confirmed bool, last int64, err error) {
	err = s.DB.QueryRowContext(ctx, `SELECT secret, confirmed, last_step FROM totp WHERE user_id = ?`, userID).Scan(&secret, &confirmed, &last)
	if errors.Is(err, sql.ErrNoRows) {
		err = nil
	}
	return
}

// StartTOTP keeps a secret until a code from it is confirmed. A confirmed one
// is left alone.
func (s *Store) StartTOTP(ctx context.Context, userID, secret string) error {
	_, err := s.DB.ExecContext(ctx, `INSERT INTO totp(user_id, secret) VALUES (?, ?)
		ON CONFLICT(user_id) DO UPDATE SET secret = excluded.secret, last_step = 0 WHERE confirmed = 0`, userID, secret)
	return err
}

// ConfirmTOTP turns the app on and replaces the recovery codes.
func (s *Store) ConfirmTOTP(ctx context.Context, userID string, step int64, hashes []string) error {
	return s.tx(ctx, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, `UPDATE totp SET confirmed = 1, last_step = ? WHERE user_id = ?`, step, userID); err != nil {
			return err
		}
		return replaceCodes(ctx, tx, userID, hashes)
	})
}

// UseTOTPStep records a used code; false when it was used already.
func (s *Store) UseTOTPStep(ctx context.Context, userID string, step int64) (bool, error) {
	return affected(s.DB.ExecContext(ctx, `UPDATE totp SET last_step = ? WHERE user_id = ? AND confirmed = 1 AND last_step < ?`, step, userID, step))
}

// UseRecoveryCode spends a code; false when there is no such code.
func (s *Store) UseRecoveryCode(ctx context.Context, userID, hash string) (bool, error) {
	return affected(s.DB.ExecContext(ctx, `DELETE FROM recovery_code WHERE user_id = ? AND code_hash = ?`, userID, hash))
}

func (s *Store) ReplaceRecoveryCodes(ctx context.Context, userID string, hashes []string) error {
	return s.tx(ctx, func(tx *sql.Tx) error { return replaceCodes(ctx, tx, userID, hashes) })
}

func replaceCodes(ctx context.Context, tx *sql.Tx, userID string, hashes []string) error {
	if _, err := tx.ExecContext(ctx, `DELETE FROM recovery_code WHERE user_id = ?`, userID); err != nil {
		return err
	}
	for _, h := range hashes {
		if _, err := tx.ExecContext(ctx, `INSERT INTO recovery_code(user_id, code_hash) VALUES (?, ?)`, userID, h); err != nil {
			return err
		}
	}
	return nil
}

func (s *Store) RecoveryCodesLeft(ctx context.Context, userID string) (n int, err error) {
	err = s.DB.QueryRowContext(ctx, `SELECT COUNT(*) FROM recovery_code WHERE user_id = ?`, userID).Scan(&n)
	return
}

func (s *Store) DisableTOTP(ctx context.Context, userID string) error {
	return s.tx(ctx, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, `DELETE FROM totp WHERE user_id = ?`, userID); err != nil {
			return err
		}
		return replaceCodes(ctx, tx, userID, nil)
	})
}

// Passkey is one registered WebAuthn credential.
type Passkey struct {
	ID         string
	UserID     string
	Name       string
	Data       []byte
	CreatedOn  string
	LastUsedOn string
}

func (s *Store) Passkeys(ctx context.Context, userID string) ([]Passkey, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT id, user_id, name, data, created_on, last_used_on FROM passkey WHERE user_id = ? ORDER BY created_on`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Passkey
	for rows.Next() {
		var p Passkey
		if err := rows.Scan(&p.ID, &p.UserID, &p.Name, &p.Data, &p.CreatedOn, &p.LastUsedOn); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

func (s *Store) AddPasskey(ctx context.Context, p Passkey) error {
	_, err := s.DB.ExecContext(ctx, `INSERT INTO passkey(id, user_id, name, data) VALUES (?, ?, ?, ?)`, p.ID, p.UserID, p.Name, string(p.Data))
	return err
}

// PasskeyUsed saves the credential's new counters after a login.
func (s *Store) PasskeyUsed(ctx context.Context, id string, data []byte) error {
	_, err := s.DB.ExecContext(ctx, `UPDATE passkey SET data = ?, last_used_on = strftime('%Y-%m-%dT%H:%M:%fZ','now') WHERE id = ?`, string(data), id)
	return err
}

func (s *Store) DeletePasskey(ctx context.Context, userID, id string) error {
	_, err := s.DB.ExecContext(ctx, `DELETE FROM passkey WHERE user_id = ? AND id = ?`, userID, id)
	return err
}

// AnyPasskey reports whether the login page should offer passkeys.
func (s *Store) AnyPasskey(ctx context.Context) (ok bool) {
	s.DB.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM passkey)`).Scan(&ok)
	return
}

// ResetProtection removes a user's authenticator app, recovery codes and
// passkeys, for someone who lost them.
func (s *Store) ResetProtection(ctx context.Context, userID string) error {
	if _, err := s.DB.ExecContext(ctx, `DELETE FROM passkey WHERE user_id = ?`, userID); err != nil {
		return err
	}
	return s.DisableTOTP(ctx, userID)
}

// Protected lists the users who have an authenticator app or a passkey.
func (s *Store) Protected(ctx context.Context) (map[string]bool, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT user_id FROM totp WHERE confirmed = 1 UNION SELECT user_id FROM passkey`)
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

// tx runs f in a transaction.
func (s *Store) tx(ctx context.Context, f func(*sql.Tx) error) error {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := f(tx); err != nil {
		return err
	}
	return tx.Commit()
}

func affected(res sql.Result, err error) (bool, error) {
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	return n == 1, err
}
