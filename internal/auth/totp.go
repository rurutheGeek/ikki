package auth

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha1"
	"crypto/subtle"
	"encoding/base32"
	"encoding/binary"
	"fmt"
	"net/url"
	"strings"
	"time"
)

// Time-based codes as authenticator apps make them (RFC 6238: HMAC-SHA1, six
// digits, 30 seconds).

const totpPeriod = 30

var b32 = base32.StdEncoding.WithPadding(base32.NoPadding)

// NewTOTPSecret returns a new secret in the form apps accept.
func NewTOTPSecret() string {
	b := make([]byte, 20)
	rand.Read(b)
	return b32.EncodeToString(b)
}

// TOTPURL is what the QR code holds.
func TOTPURL(secret, account string) string {
	return "otpauth://totp/ikki:" + url.PathEscape(account) + "?secret=" + secret + "&issuer=ikki"
}

func totpCode(key []byte, step int64) string {
	var msg [8]byte
	binary.BigEndian.PutUint64(msg[:], uint64(step))
	m := hmac.New(sha1.New, key)
	m.Write(msg[:])
	h := m.Sum(nil)
	v := binary.BigEndian.Uint32(h[h[len(h)-1]&0xf:]) & 0x7fffffff
	return fmt.Sprintf("%06d", v%1_000_000)
}

// TOTPAt returns the code of a secret at a time.
func TOTPAt(secret string, t time.Time) (string, error) {
	key, err := b32.DecodeString(secret)
	if err != nil {
		return "", err
	}
	return totpCode(key, t.Unix()/totpPeriod), nil
}

// CheckTOTP returns the time step the code belongs to. One step of clock
// difference is allowed either way, and only steps after last count.
func CheckTOTP(secret, code string, t time.Time, last int64) (int64, bool) {
	key, err := b32.DecodeString(secret)
	if err != nil || len(code) != 6 {
		return 0, false
	}
	now := t.Unix() / totpPeriod
	for step := now - 1; step <= now+1; step++ {
		if step > last && subtle.ConstantTimeCompare([]byte(totpCode(key, step)), []byte(code)) == 1 {
			return step, true
		}
	}
	return 0, false
}

// NewRecoveryCodes returns codes to show once, and the hashes to keep.
func NewRecoveryCodes() (codes, hashes []string) {
	for range 10 {
		b := make([]byte, 7)
		rand.Read(b)
		s := strings.ToLower(b32.EncodeToString(b))[:10] // 50 random bits
		codes = append(codes, s[:5]+"-"+s[5:])
		hashes = append(hashes, HashToken(s))
	}
	return codes, hashes
}

// NormalizeCode drops the spaces and dashes people type in codes.
func NormalizeCode(s string) string {
	return strings.ToLower(strings.NewReplacer(" ", "", "-", "", "　", "").Replace(strings.TrimSpace(s)))
}
