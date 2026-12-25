package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"slices"

	"github.com/rurutheGeek/ikki/internal/db"
	"github.com/rurutheGeek/ikki/internal/media"
)

// Features are the plugins that are on until a user turns them off. Each is
// also an entry of the side menu.
var Features = []string{"genres", "calendar", "statistics", "compare"}

// PluginOn reports whether the user has a plugin on.
func (p Preferences) PluginOn(id string) bool {
	if slices.Contains(Features, id) {
		return !slices.Contains(p.FeaturesOff, id)
	}
	return slices.Contains(p.Plugins, id)
}

// WithPlugin turns a plugin on or off.
func (p Preferences) WithPlugin(id string, on bool) Preferences {
	without := func(l []string) []string {
		return slices.DeleteFunc(slices.Clone(l), func(x string) bool { return x == id })
	}
	if slices.Contains(Features, id) {
		if on == p.PluginOn(id) {
			return p
		}
		p.FeaturesOff = without(p.FeaturesOff)
		if on {
			p.HiddenMenu = without(p.HiddenMenu) // back where it can be found
		} else {
			p.FeaturesOff = append(p.FeaturesOff, id)
		}
		return p
	}
	p.Plugins = without(p.Plugins)
	if on {
		p.Plugins = append(p.Plugins, id)
	}
	return p
}

// What a plugin keeps belongs to a user, or with userID "" to the plugin itself.

// PluginData returns what a plugin keeps for a user under keys that start with
// prefix, which may be empty.
func (s *Store) PluginData(ctx context.Context, userID, pluginID, prefix string) (map[string]json.RawMessage, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT key, value FROM plugin_data WHERE coalesce(user_id, '') = ? AND plugin_id = ?
		AND substr(key, 1, length(?)) = ?`, userID, pluginID, prefix, prefix)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]json.RawMessage{}
	for rows.Next() {
		var k, v string
		if err := rows.Scan(&k, &v); err != nil {
			return nil, err
		}
		out[k] = json.RawMessage(v)
	}
	return out, rows.Err()
}

// PluginValue returns one of the values, or media.ErrNotFound.
func (s *Store) PluginValue(ctx context.Context, userID, pluginID, key string) (json.RawMessage, error) {
	var v string
	err := s.DB.QueryRowContext(ctx, `SELECT value FROM plugin_data WHERE coalesce(user_id, '') = ? AND plugin_id = ? AND key = ?`, userID, pluginID, key).Scan(&v)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, media.ErrNotFound
	}
	return json.RawMessage(v), err
}

func (s *Store) SetPluginValue(ctx context.Context, userID, pluginID, key string, value json.RawMessage) error {
	_, err := s.DB.ExecContext(ctx, `INSERT INTO plugin_data(user_id, plugin_id, key, value, updated_on) VALUES (nullif(?,''),?,?,?,?)
		ON CONFLICT (coalesce(user_id, ''), plugin_id, key) DO UPDATE SET value = excluded.value, updated_on = excluded.updated_on`,
		userID, pluginID, key, string(value), db.Now())
	return err
}

func (s *Store) DeletePluginValue(ctx context.Context, userID, pluginID, key string) error {
	_, err := s.DB.ExecContext(ctx, `DELETE FROM plugin_data WHERE coalesce(user_id, '') = ? AND plugin_id = ? AND key = ?`, userID, pluginID, key)
	return err
}
