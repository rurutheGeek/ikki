package main

import (
	"context"
	"os"
	"strings"
	"testing"

	"github.com/rurutheGeek/ikki/internal/config"
)

// NF-4: a data directory that belongs to someone else is named in the error.
func TestUnwritableDataDir(t *testing.T) {
	if os.Getuid() == 0 {
		t.Skip("root can write everywhere")
	}
	dir := t.TempDir()
	if err := os.Chmod(dir, 0o500); err != nil {
		t.Fatal(err)
	}
	_, err := openStore(context.Background(), config.Config{DataDir: dir})
	if err == nil || !strings.Contains(err.Error(), dir) || !strings.Contains(err.Error(), "chown") {
		t.Fatalf("error does not say how to fix it: %v", err)
	}
	if err := os.Chmod(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	st, err := openStore(context.Background(), config.Config{DataDir: dir})
	if err != nil {
		t.Fatal(err)
	}
	st.DB.Close()
}
