// Package store holds database queries used by the web and API layers.
package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"slices"
	"strings"

	"github.com/rurutheGeek/ikki/internal/auth"
	"github.com/rurutheGeek/ikki/internal/db"
	"github.com/rurutheGeek/ikki/internal/media"
)

type Store struct {
	DB *sql.DB
	// Incomplete is told when something is recorded on a work that lacks its
	// details. Optional.
	Incomplete func()
	// Records lists what plugins keep that belongs into an export. Optional.
	Records func() []RecordKind
}

// RecordKind is a list in an export that belongs to a plugin. The plugin keeps
// each record under "Name:id"; Key is where the id is in the record.
type RecordKind struct{ Plugin, Name, Key string }

type ReviewScale string

const (
	OutOfFive        ReviewScale = "out_of_five"
	OutOfTen         ReviewScale = "out_of_ten"
	OutOfHundred     ReviewScale = "out_of_hundred"
	ThreePointSmiley ReviewScale = "three_point_smiley"
)

// Preferences are per-user settings (Ryot's user preferences, trimmed to media).
type Preferences struct {
	Language          string            `json:"language,omitempty"`
	ColorScheme       string            `json:"color_scheme,omitempty"` // light | dark | auto
	ReviewScale       ReviewScale       `json:"review_scale,omitempty"`
	DefaultVisibility string            `json:"default_visibility,omitempty"`
	ShowSpoilers      bool              `json:"show_spoilers,omitempty"`
	DisableNSFW       bool              `json:"disable_nsfw,omitempty"`
	DisabledLots      []media.Lot       `json:"disabled_lots,omitempty"`
	HiddenMenu        []string          `json:"hidden_menu,omitempty"` // other side menu entries
	DashboardHidden   []string          `json:"dashboard_hidden,omitempty"`
	Plugins           []string          `json:"plugins,omitempty"` // the plugins turned on
	FeaturesOff       []string          `json:"features_off,omitempty"`
	DateFormat        string            `json:"date_format,omitempty"`
	Notifications     NotificationPrefs `json:"notifications"`
}

type NotificationPrefs struct {
	NewEpisode    bool `json:"new_episode"`
	StatusChanged bool `json:"status_changed"`
	ReleaseDate   bool `json:"release_date"`
	NewReview     bool `json:"new_review"`
	NewWork       bool `json:"new_work"`
	ReviewReply   bool `json:"review_reply"`
	ReminderDue   bool `json:"reminder_due"`
}

func DefaultPreferences(lang string) Preferences {
	return Preferences{
		Language:          lang,
		ColorScheme:       "auto",
		ReviewScale:       OutOfFive,
		DefaultVisibility: "public",
		DateFormat:        "2006-01-02",
		Notifications: NotificationPrefs{NewEpisode: true, StatusChanged: true, ReleaseDate: true,
			NewReview: true, NewWork: true, ReviewReply: true, ReminderDue: true},
	}
}

// MenuShown reports whether a side menu entry is wanted.
func (p Preferences) MenuShown(key string) bool { return !slices.Contains(p.HiddenMenu, key) }

// LotEnabled reports whether the user wants to see a kind. Those of a plugin
// need the plugin to be on.
func (p Preferences) LotEnabled(l media.Lot) bool {
	return p.LotOffered(l) && !slices.Contains(p.DisabledLots, l)
}

// LotOffered reports whether a kind is there for the user to turn on and off.
func (p Preferences) LotOffered(l media.Lot) bool {
	k := media.KindOf(l)
	return k == nil || p.PluginOn(k.Plugin)
}

// HiddenLots are the kinds the user does not want to see.
func (p Preferences) HiddenLots() []media.Lot {
	return slices.DeleteFunc(media.AllLots(), p.LotEnabled)
}

type User struct {
	ID          string
	Name        string
	Lot         string
	Preferences Preferences
	HasPassword bool
	IsDisabled  bool
	CreatedOn   string
	LastLoginOn string
}

func (u *User) IsAdmin() bool { return u != nil && u.Lot == "admin" }

var ErrNameTaken = errors.New("name taken")

func (s *Store) CountUsers(ctx context.Context) (int, error) {
	var n int
	err := s.DB.QueryRowContext(ctx, `SELECT count(*) FROM user`).Scan(&n)
	return n, err
}

// CreateUser makes a user. The first user becomes admin.
func (s *Store) CreateUser(ctx context.Context, name, password, oidcIssuerID, lang string) (*User, error) {
	name = strings.TrimSpace(name)
	// count and insert in one write transaction, so two first sign-ups at
	// the same moment cannot both become admin
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	var n int
	if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM user`).Scan(&n); err != nil {
		return nil, err
	}
	lot := "normal"
	if n == 0 {
		lot = "admin"
	}
	prefs, _ := json.Marshal(DefaultPreferences(lang))
	id := db.NewID("usr")
	var pw, oidc any
	if password != "" {
		pw = auth.HashPassword(password)
	}
	if oidcIssuerID != "" {
		oidc = oidcIssuerID
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO user(id, name, password, lot, preferences, oidc_issuer_id) VALUES (?,?,?,?,?,?)`,
		id, name, pw, lot, string(prefs), oidc)
	if err == nil {
		err = tx.Commit()
	}
	if err != nil {
		if strings.Contains(err.Error(), "UNIQUE") {
			return nil, ErrNameTaken
		}
		return nil, err
	}
	if err := s.CreateDefaultCollections(ctx, id); err != nil {
		return nil, err
	}
	return s.User(ctx, id)
}

const userCols = `id, name, lot, preferences, password IS NOT NULL, is_disabled, created_on, coalesce(last_login_on,'')`

func scanUser(sc interface{ Scan(...any) error }) (*User, error) {
	var u User
	var prefs string
	if err := sc.Scan(&u.ID, &u.Name, &u.Lot, &prefs, &u.HasPassword, &u.IsDisabled, &u.CreatedOn, &u.LastLoginOn); err != nil {
		return nil, err
	}
	u.Preferences = DefaultPreferences("en")
	json.Unmarshal([]byte(prefs), &u.Preferences)
	return &u, nil
}

func (s *Store) User(ctx context.Context, id string) (*User, error) {
	return scanUser(s.DB.QueryRowContext(ctx, `SELECT `+userCols+` FROM user WHERE id = ?`, id))
}

func (s *Store) UserByName(ctx context.Context, name string) (*User, error) {
	return scanUser(s.DB.QueryRowContext(ctx, `SELECT `+userCols+` FROM user WHERE name = ?`, name))
}

func (s *Store) UserByOIDC(ctx context.Context, sub string) (*User, error) {
	return scanUser(s.DB.QueryRowContext(ctx, `SELECT `+userCols+` FROM user WHERE oidc_issuer_id = ?`, sub))
}

func (s *Store) Users(ctx context.Context) ([]*User, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT `+userCols+` FROM user ORDER BY created_on`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*User
	for rows.Next() {
		u, err := scanUser(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, u)
	}
	return out, rows.Err()
}

// Login checks a name and password and returns the user.
func (s *Store) Login(ctx context.Context, name, password string) (*User, error) {
	var id string
	var hash sql.NullString
	var disabled bool
	err := s.DB.QueryRowContext(ctx, `SELECT id, password, is_disabled FROM user WHERE name = ?`, strings.TrimSpace(name)).Scan(&id, &hash, &disabled)
	if err != nil || !hash.Valid {
		auth.CheckDummy(password) // same time whether or not the name exists
		return nil, auth.ErrInvalid
	}
	if !auth.CheckPassword(hash.String, password) || disabled {
		return nil, auth.ErrInvalid
	}
	return s.User(ctx, id)
}

func (s *Store) SetPassword(ctx context.Context, id, password string) error {
	_, err := s.DB.ExecContext(ctx, `UPDATE user SET password = ? WHERE id = ?`, auth.HashPassword(password), id)
	return err
}

func (s *Store) SetPreferences(ctx context.Context, id string, p Preferences) error {
	b, _ := json.Marshal(p)
	_, err := s.DB.ExecContext(ctx, `UPDATE user SET preferences = ? WHERE id = ?`, string(b), id)
	return err
}

func (s *Store) SetUserName(ctx context.Context, id, name string) error {
	_, err := s.DB.ExecContext(ctx, `UPDATE user SET name = ? WHERE id = ?`, strings.TrimSpace(name), id)
	if err != nil && strings.Contains(err.Error(), "UNIQUE") {
		return ErrNameTaken
	}
	return err
}

func (s *Store) SetUserAdmin(ctx context.Context, id string, admin bool) error {
	lot := "normal"
	if admin {
		lot = "admin"
	}
	_, err := s.DB.ExecContext(ctx, `UPDATE user SET lot = ? WHERE id = ?`, lot, id)
	return err
}

func (s *Store) SetUserDisabled(ctx context.Context, id string, disabled bool) error {
	_, err := s.DB.ExecContext(ctx, `UPDATE user SET is_disabled = ? WHERE id = ?`, disabled, id)
	if err == nil && disabled {
		s.DB.ExecContext(ctx, `DELETE FROM session WHERE user_id = ?`, id)
	}
	return err
}

func (s *Store) DeleteUser(ctx context.Context, id string) error {
	_, err := s.DB.ExecContext(ctx, `DELETE FROM user WHERE id = ?`, id)
	return err
}
