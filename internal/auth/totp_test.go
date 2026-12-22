package auth

import (
	"strings"
	"testing"
	"time"
)

// The SHA-1 test values of RFC 6238, appendix B, cut to six digits.
func TestTOTP(t *testing.T) {
	secret := b32.EncodeToString([]byte("12345678901234567890"))
	for unix, want := range map[int64]string{59: "287082", 1111111109: "081804", 1234567890: "005924", 2000000000: "279037"} {
		if got, _ := TOTPAt(secret, time.Unix(unix, 0)); got != want {
			t.Errorf("at %d = %s, want %s", unix, got, want)
		}
	}
	now := time.Unix(1111111109, 0)
	step, ok := CheckTOTP(secret, "081804", now.Add(29*time.Second), 0)
	if !ok {
		t.Fatal("a code of the previous step is refused")
	}
	if _, ok := CheckTOTP(secret, "081804", now, step); ok {
		t.Fatal("a code works twice")
	}
	if _, ok := CheckTOTP(secret, "081804", now.Add(2*time.Minute), 0); ok {
		t.Fatal("an old code is accepted")
	}
}

func TestRecoveryCodes(t *testing.T) {
	codes, hashes := NewRecoveryCodes()
	if len(codes) != 10 || len(codes[0]) != 11 || codes[0] == codes[1] {
		t.Fatalf("codes = %v", codes)
	}
	if HashToken(NormalizeCode(" "+strings.ToUpper(codes[3])+" ")) != hashes[3] {
		t.Fatal("a typed code does not match")
	}
}
