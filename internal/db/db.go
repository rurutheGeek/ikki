// Package db opens the SQLite database and applies migrations.
package db

import (
	"context"
	"crypto/rand"
	"database/sql"
	"embed"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"time"

	_ "modernc.org/sqlite"
)

//go:embed migrations/*.sql
var migrations embed.FS

// Open opens (and creates) the database at path and migrates it.
func Open(ctx context.Context, path string) (*sql.DB, error) {
	dsn := "file:" + path + "?_pragma=journal_mode(WAL)&_pragma=foreign_keys(1)" +
		"&_pragma=busy_timeout(5000)&_pragma=synchronous(NORMAL)&_pragma=cache_size(-2000)" +
		"&_txlock=immediate"
	d, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, err
	}
	// SQLite allows one writer. A small pool keeps memory low.
	d.SetMaxOpenConns(4)
	d.SetMaxIdleConns(1)
	d.SetConnMaxIdleTime(time.Minute)
	if err := d.PingContext(ctx); err != nil {
		return nil, err
	}
	known, err := fs.Sub(migrations, "migrations")
	if err == nil {
		err = migrate(ctx, d, known, path)
	}
	if err != nil {
		d.Close()
		return nil, err
	}
	return d, nil
}

// ErrNewer means that a newer ikki has already changed this database.
var ErrNewer = errors.New("this database was last used by a newer version of ikki")

// migrate applies the migrations in known (*.sql, in the order of their names)
// that the database at path does not have yet. A database that is already in
// use is copied first, see BackupName.
func migrate(ctx context.Context, d *sql.DB, known fs.FS, path string) error {
	if _, err := d.ExecContext(ctx, `CREATE TABLE IF NOT EXISTS schema_migration (name TEXT PRIMARY KEY, applied_on TEXT NOT NULL)`); err != nil {
		return err
	}
	names, err := fs.Glob(known, "*.sql")
	if err != nil {
		return err
	}
	sort.Strings(names)
	applied, err := appliedMigrations(ctx, d)
	if err != nil {
		return err
	}
	// An older ikki does not know what the unknown changes mean and could
	// write rows that the newer one cannot read, so it must not start.
	for _, name := range applied {
		if !slices.Contains(names, name) {
			return fmt.Errorf("%w (it has %s): run that version or a newer one, or restore a backup made before the update", ErrNewer, name)
		}
	}
	pending := slices.DeleteFunc(names, func(name string) bool { return slices.Contains(applied, name) })
	if len(pending) == 0 {
		return nil
	}
	if len(applied) > 0 {
		file := filepath.Join(filepath.Dir(path), BackupName(pending[0]))
		if err := Backup(ctx, d, file); err != nil {
			return fmt.Errorf("the database was not updated, because the copy %s could not be made first: %w", file, err)
		}
	}
	for _, name := range pending {
		body, err := fs.ReadFile(known, name)
		if err != nil {
			return err
		}
		tx, err := d.BeginTx(ctx, nil)
		if err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, string(body)); err != nil {
			tx.Rollback()
			return fmt.Errorf("migration %s: %w", name, err)
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO schema_migration(name, applied_on) VALUES (?, ?)`, name, Now()); err != nil {
			tx.Rollback()
			return err
		}
		if err := tx.Commit(); err != nil {
			return err
		}
	}
	return nil
}

func appliedMigrations(ctx context.Context, d *sql.DB) ([]string, error) {
	rows, err := d.QueryContext(ctx, `SELECT name FROM schema_migration ORDER BY name`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			return nil, err
		}
		out = append(out, name)
	}
	return out, rows.Err()
}

// BackupName is the file, next to the database, that holds the copy made
// before the given migration: ikki-before-0007.db for 0007_something.sql.
func BackupName(migration string) string {
	number, _, _ := strings.Cut(migration, "_")
	return "ikki-before-" + number + ".db"
}

// Backup writes a consistent copy of the database to file, also while others
// write. It writes a temporary file first, so a failed backup never removes
// the previous one.
func Backup(ctx context.Context, d *sql.DB, file string) error {
	tmp := file + ".tmp"
	os.Remove(tmp)
	_, err := d.ExecContext(ctx, `VACUUM INTO ?`, tmp)
	if err == nil {
		err = os.Rename(tmp, file)
	}
	if err != nil {
		os.Remove(tmp)
	}
	return err
}

// NewID returns a random id with a short type prefix, like Ryot's ids.
func NewID(prefix string) string {
	b := make([]byte, 10)
	rand.Read(b)
	return prefix + "_" + hex.EncodeToString(b)
}

// Now returns the current time in the format stored in the database.
func Now() string { return FormatTime(time.Now()) }

// FormatTime formats t like SQLite's strftime('%Y-%m-%dT%H:%M:%fZ').
func FormatTime(t time.Time) string { return t.UTC().Format("2006-01-02T15:04:05.000Z") }

// ParseTime parses a stored time. Zero time on error.
func ParseTime(s string) time.Time {
	for _, layout := range []string{"2006-01-02T15:04:05.000Z", time.RFC3339Nano, "2006-01-02"} {
		if t, err := time.Parse(layout, s); err == nil {
			return t
		}
	}
	return time.Time{}
}
