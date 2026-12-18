package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"

	"github.com/rurutheGeek/ikki/internal/db"
	"github.com/rurutheGeek/ikki/internal/media"
)

// SystemCollections are created for every user, like Ryot's default collections.
var SystemCollections = []struct{ System, Name string }{
	{"watchlist", "Watchlist"},
	{"in_progress", "In Progress"},
	{"completed", "Completed"},
	{"monitoring", "Monitoring"},
	{"owned", "Owned"},
	{"reminders", "Reminders"},
	{"custom", "Custom"},
}

// InformationField is a per-collection custom field (Ryot's information template).
type InformationField struct {
	Name     string `json:"name"`
	Type     string `json:"type"` // string | number | date | boolean
	Required bool   `json:"required,omitempty"`
}

type Collection struct {
	ID            string
	UserID        string
	OwnerName     string
	Name          string
	Description   string
	System        string
	Template      []InformationField
	Count         int
	Collaborators []string // user ids
	LastUpdatedOn string
}

func (c *Collection) CanEdit(userID string) bool {
	if c.UserID == userID {
		return true
	}
	for _, id := range c.Collaborators {
		if id == userID {
			return true
		}
	}
	return false
}

func (s *Store) CreateDefaultCollections(ctx context.Context, userID string) error {
	for _, c := range SystemCollections {
		tmpl := "[]"
		if c.System == "reminders" {
			tmpl = `[{"name":"Reminder","type":"date","required":true},{"name":"Text","type":"string"}]`
		}
		_, err := s.DB.ExecContext(ctx, `INSERT OR IGNORE INTO collection(id, user_id, name, system_name, information_template) VALUES (?,?,?,?,?)`,
			db.NewID("col"), userID, c.Name, c.System, tmpl)
		if err != nil {
			return err
		}
	}
	return nil
}

// SystemCollection returns the id of a user's default collection.
func (s *Store) SystemCollection(ctx context.Context, userID, system string) (string, error) {
	var id string
	err := s.DB.QueryRowContext(ctx, `SELECT id FROM collection WHERE user_id = ? AND system_name = ?`, userID, system).Scan(&id)
	return id, err
}

const collectionCols = `c.id, c.user_id, u.name, c.name, coalesce(c.description,''), coalesce(c.system_name,''),
	c.information_template, (SELECT count(*) FROM collection_entity e WHERE e.collection_id = c.id), c.last_updated_on`

func (s *Store) scanCollections(ctx context.Context, rows *sql.Rows) ([]*Collection, error) {
	defer rows.Close()
	var out []*Collection
	for rows.Next() {
		var c Collection
		var tmpl string
		if err := rows.Scan(&c.ID, &c.UserID, &c.OwnerName, &c.Name, &c.Description, &c.System, &tmpl, &c.Count, &c.LastUpdatedOn); err != nil {
			return nil, err
		}
		json.Unmarshal([]byte(tmpl), &c.Template)
		out = append(out, &c)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	rows.Close()
	for _, c := range out {
		c.Collaborators = s.collaborators(ctx, c.ID)
	}
	return out, nil
}

func (s *Store) collaborators(ctx context.Context, id string) []string {
	rows, err := s.DB.QueryContext(ctx, `SELECT user_id FROM collection_collaborator WHERE collection_id = ?`, id)
	if err != nil {
		return nil
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var u string
		rows.Scan(&u)
		out = append(out, u)
	}
	return out
}

// Collections returns collections a user owns or collaborates on.
func (s *Store) Collections(ctx context.Context, userID string) ([]*Collection, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT `+collectionCols+` FROM collection c JOIN user u ON u.id = c.user_id
		WHERE c.user_id = ? OR c.id IN (SELECT collection_id FROM collection_collaborator WHERE user_id = ?)
		ORDER BY c.system_name IS NULL, c.created_on`, userID, userID)
	if err != nil {
		return nil, err
	}
	return s.scanCollections(ctx, rows)
}

func (s *Store) Collection(ctx context.Context, id string) (*Collection, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT `+collectionCols+` FROM collection c JOIN user u ON u.id = c.user_id WHERE c.id = ?`, id)
	if err != nil {
		return nil, err
	}
	cs, err := s.scanCollections(ctx, rows)
	if err != nil {
		return nil, err
	}
	if len(cs) == 0 {
		return nil, media.ErrNotFound
	}
	return cs[0], nil
}

var ErrSystemCollection = errors.New("default collections cannot be changed")

// SaveCollection creates or updates a user collection.
func (s *Store) SaveCollection(ctx context.Context, userID string, c Collection) (string, error) {
	tmpl, _ := json.Marshal(c.Template)
	if c.Template == nil {
		tmpl = []byte("[]")
	}
	name := strings.TrimSpace(c.Name)
	if c.ID == "" {
		c.ID = db.NewID("col")
		if _, err := s.DB.ExecContext(ctx, `INSERT INTO collection(id, user_id, name, description, information_template) VALUES (?,?,?,?,?)`,
			c.ID, userID, name, nullStr(c.Description), string(tmpl)); err != nil {
			if strings.Contains(err.Error(), "UNIQUE") {
				return "", ErrNameTaken
			}
			return "", err
		}
	} else {
		old, err := s.Collection(ctx, c.ID)
		if err != nil || old.UserID != userID {
			return "", media.ErrNotFound
		}
		if old.System != "" && old.System != "custom" {
			name = old.Name
		}
		if _, err := s.DB.ExecContext(ctx, `UPDATE collection SET name=?, description=?, information_template=?, last_updated_on=? WHERE id=?`,
			name, nullStr(c.Description), string(tmpl), db.Now(), c.ID); err != nil {
			if strings.Contains(err.Error(), "UNIQUE") {
				return "", ErrNameTaken
			}
			return "", err
		}
		s.DB.ExecContext(ctx, `DELETE FROM collection_collaborator WHERE collection_id = ?`, c.ID)
	}
	for _, u := range c.Collaborators {
		if u != userID {
			s.DB.ExecContext(ctx, `INSERT OR IGNORE INTO collection_collaborator(collection_id, user_id) VALUES (?,?)`, c.ID, u)
		}
	}
	return c.ID, nil
}

func (s *Store) DeleteCollection(ctx context.Context, userID, id string) error {
	c, err := s.Collection(ctx, id)
	if err != nil || c.UserID != userID {
		return media.ErrNotFound
	}
	if c.System != "" {
		return ErrSystemCollection
	}
	_, err = s.DB.ExecContext(ctx, `DELETE FROM collection WHERE id = ?`, id)
	return err
}

// AddToCollection adds an entity. Info holds values for the information template.
func (s *Store) AddToCollection(ctx context.Context, userID, collectionID, entityLot, entityID string, info map[string]string) error {
	if collectionID == "" {
		return media.ErrNotFound
	}
	b, _ := json.Marshal(info)
	if info == nil {
		b = []byte("{}")
	}
	_, err := s.DB.ExecContext(ctx, `INSERT INTO collection_entity(id, collection_id, entity_lot, entity_id, added_by_user_id, information, rank)
		VALUES (?,?,?,?,?,?, (SELECT coalesce(max(rank),0)+1 FROM collection_entity WHERE collection_id = ?))
		ON CONFLICT(collection_id, entity_lot, entity_id) DO UPDATE SET information = excluded.information, last_updated_on = excluded.last_updated_on`,
		db.NewID("cen"), collectionID, entityLot, entityID, userID, string(b), collectionID)
	if err == nil {
		s.DB.ExecContext(ctx, `UPDATE collection SET last_updated_on = ? WHERE id = ?`, db.Now(), collectionID)
		s.TouchUserEntity(ctx, userID, entityLot, entityID)
	}
	return err
}

func (s *Store) RemoveFromCollection(ctx context.Context, collectionID, entityLot, entityID string) error {
	if collectionID == "" {
		return nil
	}
	_, err := s.DB.ExecContext(ctx, `DELETE FROM collection_entity WHERE collection_id = ? AND entity_lot = ? AND entity_id = ?`, collectionID, entityLot, entityID)
	return err
}

// EntityCollections returns the collections (visible to user) that contain an entity.
func (s *Store) EntityCollections(ctx context.Context, userID, entityLot, entityID string) ([]*Collection, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT `+collectionCols+` FROM collection c JOIN user u ON u.id = c.user_id
		JOIN collection_entity e ON e.collection_id = c.id AND e.entity_lot = ? AND e.entity_id = ?
		WHERE c.user_id = ? OR c.id IN (SELECT collection_id FROM collection_collaborator WHERE user_id = ?)
		ORDER BY c.created_on`, entityLot, entityID, userID, userID)
	if err != nil {
		return nil, err
	}
	return s.scanCollections(ctx, rows)
}

type CollectionEntry struct {
	EntityLot   string
	EntityID    string
	Information map[string]string
	Rank        float64
	AddedBy     string
	CreatedOn   string
}

func (s *Store) CollectionEntries(ctx context.Context, collectionID string, limit, offset int) ([]CollectionEntry, int, error) {
	var total int
	s.DB.QueryRowContext(ctx, `SELECT count(*) FROM collection_entity WHERE collection_id = ?`, collectionID).Scan(&total)
	rows, err := s.DB.QueryContext(ctx, `SELECT e.entity_lot, e.entity_id, e.information, e.rank, coalesce(u.name,''), e.created_on
		FROM collection_entity e LEFT JOIN user u ON u.id = e.added_by_user_id
		WHERE e.collection_id = ? ORDER BY e.rank DESC LIMIT ? OFFSET ?`, collectionID, limit, offset)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	var out []CollectionEntry
	for rows.Next() {
		var e CollectionEntry
		var info string
		rows.Scan(&e.EntityLot, &e.EntityID, &info, &e.Rank, &e.AddedBy, &e.CreatedOn)
		json.Unmarshal([]byte(info), &e.Information)
		out = append(out, e)
	}
	return out, total, rows.Err()
}

// MoveInCollection sets the rank of an entity (higher shows first).
func (s *Store) MoveInCollection(ctx context.Context, collectionID, entityLot, entityID string, rank float64) error {
	_, err := s.DB.ExecContext(ctx, `UPDATE collection_entity SET rank = ? WHERE collection_id = ? AND entity_lot = ? AND entity_id = ?`, rank, collectionID, entityLot, entityID)
	return err
}
