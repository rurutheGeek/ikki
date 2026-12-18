// Package auth handles passwords, sessions and API tokens.
package auth

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"runtime/debug"
	"strings"
	"time"

	"golang.org/x/crypto/argon2"

	"github.com/rurutheGeek/ikki/internal/db"
)

const SessionTTL = 30 * 24 * time.Hour

var ErrInvalid = errors.New("invalid credentials")

// argon2id parameters. Memory is kept modest so logins stay light.
const (
	argonTime    = 2
	argonMemory  = 19 * 1024 // KiB
	argonThreads = 1
	argonKeyLen  = 32
)

// hashing costs 19MiB each: allow two at a time so a burst of logins cannot
// exhaust memory.
var hashSlots = make(chan struct{}, 2)

func argon(pw, salt []byte, t, m uint32, p uint8, n uint32) []byte {
	hashSlots <- struct{}{}
	key := argon2.IDKey(pw, salt, t, m, p, n)
	<-hashSlots
	if len(hashSlots) == 0 {
		// hand the 19MiB back to the system now: logins are rare, and the
		// runtime would otherwise keep it for a long time
		debug.FreeOSMemory()
	}
	return key
}

// dummyHash is checked when a user does not exist, so both cases take as
// long. It is written out (made once by HashPassword) so that starting the
// server does not spend 19MiB computing it.
const dummyHash = "$argon2id$v=19$m=19456,t=2,p=1$FN9W2zSg4qKSD117r8EAzA$uyXRDwonKOk3AIQeFlQTvpEAHelzx1qLeCgYx1N8Mag"

// CheckDummy spends the same time as a real password check.
func CheckDummy(pw string) { CheckPassword(dummyHash, pw) }

func HashPassword(pw string) string {
	salt := make([]byte, 16)
	rand.Read(salt)
	key := argon([]byte(pw), salt, argonTime, argonMemory, argonThreads, argonKeyLen)
	return fmt.Sprintf("$argon2id$v=19$m=%d,t=%d,p=%d$%s$%s", argonMemory, argonTime, argonThreads,
		base64.RawStdEncoding.EncodeToString(salt), base64.RawStdEncoding.EncodeToString(key))
}

func CheckPassword(hash, pw string) bool {
	parts := strings.Split(hash, "$")
	if len(parts) != 6 || parts[1] != "argon2id" {
		return false
	}
	var m, t uint32
	var p uint8
	if _, err := fmt.Sscanf(parts[3], "m=%d,t=%d,p=%d", &m, &t, &p); err != nil {
		return false
	}
	salt, err := base64.RawStdEncoding.DecodeString(parts[4])
	if err != nil {
		return false
	}
	want, err := base64.RawStdEncoding.DecodeString(parts[5])
	if err != nil {
		return false
	}
	if m > 256*1024 || t > 10 || p == 0 || len(want) > 64 {
		return false // not a hash ikki wrote
	}
	got := argon([]byte(pw), salt, t, m, p, uint32(len(want)))
	return subtle.ConstantTimeCompare(got, want) == 1
}

// NewToken returns a random token and its hash for storage.
func NewToken() (token, hash string) {
	b := make([]byte, 32)
	rand.Read(b)
	token = base64.RawURLEncoding.EncodeToString(b)
	return token, HashToken(token)
}

func HashToken(token string) string {
	s := sha256.Sum256([]byte(token))
	return hex.EncodeToString(s[:])
}

// CreateSession stores a new session and returns its token.
func CreateSession(ctx context.Context, d *sql.DB, userID, userAgent string) (string, error) {
	token, hash := NewToken()
	_, err := d.ExecContext(ctx, `INSERT INTO session(token_hash, user_id, expires_on, user_agent) VALUES (?,?,?,?)`,
		hash, userID, db.FormatTime(time.Now().Add(SessionTTL)), userAgent)
	if err != nil {
		return "", err
	}
	d.ExecContext(ctx, `UPDATE user SET last_login_on = ? WHERE id = ?`, db.Now(), userID)
	return token, nil
}

// SessionUser returns the user id for a session token, or "".
func SessionUser(ctx context.Context, d *sql.DB, token string) string {
	if token == "" {
		return ""
	}
	var uid string
	err := d.QueryRowContext(ctx, `SELECT s.user_id FROM session s JOIN user u ON u.id = s.user_id
		WHERE s.token_hash = ? AND s.expires_on > ? AND u.is_disabled = 0`, HashToken(token), db.Now()).Scan(&uid)
	if err != nil {
		return ""
	}
	return uid
}

// DeleteOtherSessions logs a user out everywhere except the session with
// keepToken ("" logs out everywhere).
func DeleteOtherSessions(ctx context.Context, d *sql.DB, userID, keepToken string) error {
	_, err := d.ExecContext(ctx, `DELETE FROM session WHERE user_id = ? AND token_hash <> ?`, userID, HashToken(keepToken))
	return err
}

func DeleteSession(ctx context.Context, d *sql.DB, token string) {
	d.ExecContext(ctx, `DELETE FROM session WHERE token_hash = ?`, HashToken(token))
}

// APITokenUser returns the user id for an API token, or "".
func APITokenUser(ctx context.Context, d *sql.DB, token string) string {
	var uid string
	h := HashToken(token)
	err := d.QueryRowContext(ctx, `SELECT t.user_id FROM api_token t JOIN user u ON u.id = t.user_id
		WHERE t.token_hash = ? AND u.is_disabled = 0`, h).Scan(&uid)
	if err != nil {
		return ""
	}
	d.ExecContext(ctx, `UPDATE api_token SET last_used_on = ? WHERE token_hash = ?`, db.Now(), h)
	return uid
}

// PurgeExpired removes expired sessions. Called opportunistically, no timer.
func PurgeExpired(ctx context.Context, d *sql.DB) {
	d.ExecContext(ctx, `DELETE FROM session WHERE expires_on <= ?`, db.Now())
}
