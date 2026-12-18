package auth

import "testing"

func TestPasswords(t *testing.T) {
	h := HashPassword("correct horse")
	if !CheckPassword(h, "correct horse") || CheckPassword(h, "wrong") {
		t.Fatal("check failed")
	}
	// the written-out dummy hash has the same cost as a real one
	if !CheckPassword(dummyHash, "ikki-no-such-user") {
		t.Fatal("dummy hash does not match its password")
	}
	for _, bad := range []string{"", "plain", "$argon2id$v=19$m=999999999,t=2,p=1$AAAA$AAAA", "$argon2id$v=19$m=19456,t=99,p=1$AAAA$AAAA"} {
		if CheckPassword(bad, "x") {
			t.Errorf("%q accepted", bad)
		}
	}
}
