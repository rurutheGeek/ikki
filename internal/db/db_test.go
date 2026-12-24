package db

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"
)

func file(body string) *fstest.MapFile { return &fstest.MapFile{Data: []byte(body)} }

func openRaw(t *testing.T, path string) *sql.DB {
	t.Helper()
	d, err := sql.Open("sqlite", "file:"+path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { d.Close() })
	return d
}

func rows(t *testing.T, path string) (n int) {
	t.Helper()
	if err := openRaw(t, path).QueryRow(`SELECT count(*) FROM a`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

// DB-6: the copy is made only when a database in use changes, and an update
// that fails leaves the data and the copy.
func TestCopyBeforeUpdate(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	path := filepath.Join(dir, "ikki.db")
	before2, before3 := filepath.Join(dir, "ikki-before-0002.db"), filepath.Join(dir, "ikki-before-0003.db")
	d := openRaw(t, path)
	known := fstest.MapFS{"0001_a.sql": file(`CREATE TABLE a (x INTEGER); INSERT INTO a VALUES (1);`)}
	for range 2 {
		if err := migrate(ctx, d, known, path); err != nil {
			t.Fatal(err)
		}
	}
	if left, _ := filepath.Glob(filepath.Join(dir, "ikki-before-*")); len(left) > 0 {
		t.Fatalf("copied without an update: %v", left)
	}

	known["0002_b.sql"] = file(`INSERT INTO a VALUES (2);`)
	known["0003_c.sql"] = file(`DELETE FROM a; INSERT INTO missing VALUES (1);`)
	err := migrate(ctx, d, known, path)
	if err == nil || !strings.Contains(err.Error(), "0003_c.sql") {
		t.Fatalf("err = %v", err)
	}
	if n := rows(t, path); n != 2 {
		t.Errorf("%d rows after a failed update, want 2", n)
	}
	if n := rows(t, before2); n != 1 {
		t.Errorf("%d rows in the copy, want 1", n)
	}

	// The next try starts later, so it does not replace the first copy.
	known["0003_c.sql"] = file(`INSERT INTO a VALUES (3);`)
	if err := migrate(ctx, d, known, path); err != nil {
		t.Fatal(err)
	}
	if a, b, c := rows(t, path), rows(t, before2), rows(t, before3); a != 3 || b != 1 || c != 2 {
		t.Errorf("rows: %d now, %d and %d in the copies", a, b, c)
	}
}

// DB-6: without a copy there is no update.
func TestNoUpdateWithoutCopy(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	path := filepath.Join(dir, "ikki.db")
	d := openRaw(t, path)
	known := fstest.MapFS{"0001_a.sql": file(`CREATE TABLE a (x INTEGER); INSERT INTO a VALUES (1);`)}
	if err := migrate(ctx, d, known, path); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(dir, "ikki-before-0002.db", "x"), 0o700); err != nil { // nothing can be written there
		t.Fatal(err)
	}
	known["0002_b.sql"] = file(`DELETE FROM a;`)
	if err := migrate(ctx, d, known, path); err == nil || !strings.Contains(err.Error(), "not updated") {
		t.Fatalf("err = %v", err)
	}
	if n := rows(t, path); n != 1 {
		t.Errorf("%d rows, want 1", n)
	}
}

// DB-7: a version that does not know the database's last change does not start
// and changes nothing.
func TestRefuseNewerDatabase(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "ikki.db")
	d, err := Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := d.Exec(`INSERT INTO schema_migration VALUES ('9999_future.sql', '')`); err != nil {
		t.Fatal(err)
	}
	d.Close()
	if d, err = Open(ctx, path); !errors.Is(err, ErrNewer) {
		if err == nil {
			d.Close()
		}
		t.Fatalf("err = %v", err)
	}
	if !strings.Contains(err.Error(), "9999_future.sql") {
		t.Errorf("err = %v", err)
	}
}
