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

// Metadata is one stored work.
type Metadata struct {
	ID               string
	Lot              media.Lot
	Source           media.Source
	Identifier       string
	Title            string // in the reader's language, see WithTitleLang
	TitleJa          string
	SourceTitle      string // the title as the source gave it
	OriginalTitle    string
	Description      string
	PublishYear      int
	PublishDate      string
	ProductionStatus string
	ProviderRating   float64
	IsNSFW           bool
	IsPartial        bool
	OriginalLanguage string
	SourceURL        string
	Images           []string
	FreeCreators     []media.FreeCreator
	Specifics        media.Specifics
	ExternalIDs      map[string]string
	CreatedByUserID  string
	LastUpdatedOn    string
	Others           []OtherRating // only filled by AddOthers
}

func (m *Metadata) Image() string {
	if m == nil || len(m.Images) == 0 {
		return ""
	}
	return m.Images[0]
}

const metadataCols = `id, lot, source, identifier, title, coalesce(original_title,''), coalesce(description,''),
	coalesce(publish_year,0), coalesce(publish_date,''), coalesce(production_status,''), coalesce(provider_rating,0),
	is_nsfw, is_partial, coalesce(original_language,''), coalesce(source_url,''), images, free_creators, specifics,
	external_ids, coalesce(created_by_user_id,''), last_updated_on, coalesce(title_ja,'')`

func scanMetadata(ctx context.Context, sc interface{ Scan(...any) error }) (*Metadata, error) {
	var m Metadata
	var images, creators, specifics, ext string
	err := sc.Scan(&m.ID, &m.Lot, &m.Source, &m.Identifier, &m.Title, &m.OriginalTitle, &m.Description,
		&m.PublishYear, &m.PublishDate, &m.ProductionStatus, &m.ProviderRating, &m.IsNSFW, &m.IsPartial,
		&m.OriginalLanguage, &m.SourceURL, &images, &creators, &specifics, &ext, &m.CreatedByUserID, &m.LastUpdatedOn, &m.TitleJa)
	if err != nil {
		return nil, err
	}
	json.Unmarshal([]byte(images), &m.Images)
	json.Unmarshal([]byte(creators), &m.FreeCreators)
	json.Unmarshal([]byte(specifics), &m.Specifics)
	json.Unmarshal([]byte(ext), &m.ExternalIDs)
	m.localize(ctx)
	return &m, nil
}

func (s *Store) Metadata(ctx context.Context, id string) (*Metadata, error) {
	m, err := scanMetadata(ctx, s.DB.QueryRowContext(ctx, `SELECT `+metadataCols+` FROM metadata WHERE id = ?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, media.ErrNotFound
	}
	return m, err
}

func (s *Store) MetadataBySource(ctx context.Context, src media.Source, lot media.Lot, identifier string) (*Metadata, error) {
	m, err := scanMetadata(ctx, s.DB.QueryRowContext(ctx, `SELECT `+metadataCols+` FROM metadata WHERE source = ? AND lot = ? AND identifier = ?`, src, lot, identifier))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, media.ErrNotFound
	}
	return m, err
}

// MetadataMany loads works by id, keeping the order of ids.
func (s *Store) MetadataMany(ctx context.Context, ids []string) ([]*Metadata, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	q := `SELECT ` + metadataCols + ` FROM metadata WHERE id IN (?` + strings.Repeat(",?", len(ids)-1) + `)`
	args := make([]any, len(ids))
	for i, id := range ids {
		args[i] = id
	}
	rows, err := s.DB.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	byID := map[string]*Metadata{}
	for rows.Next() {
		m, err := scanMetadata(ctx, rows)
		if err != nil {
			return nil, err
		}
		byID[m.ID] = m
	}
	out := make([]*Metadata, 0, len(ids))
	for _, id := range ids {
		if m, ok := byID[id]; ok {
			out = append(out, m)
		}
	}
	return out, rows.Err()
}

// EnsurePartial stores a search result so it has an id. Existing rows are kept.
func (s *Store) EnsurePartial(ctx context.Context, it media.SearchItem) (string, error) {
	return ensurePartial(ctx, s.DB, it)
}

// querier is the database or a transaction.
type querier interface {
	ExecContext(ctx context.Context, q string, args ...any) (sql.Result, error)
	QueryRowContext(ctx context.Context, q string, args ...any) *sql.Row
}

func ensurePartial(ctx context.Context, q querier, it media.SearchItem) (id string, err error) {
	const find = `SELECT id FROM metadata WHERE source = ? AND lot = ? AND identifier = ?`
	if err = q.QueryRowContext(ctx, find, it.Source, it.Lot, it.Identifier).Scan(&id); !errors.Is(err, sql.ErrNoRows) {
		return id, err
	}
	images := "[]"
	if it.Image != "" {
		b, _ := json.Marshal([]string{it.Image})
		images = string(b)
	}
	if _, err = q.ExecContext(ctx, `INSERT INTO metadata(id, lot, source, identifier, title, publish_year, images, is_partial, title_ja)
		VALUES (?,?,?,?,?,?,?,1,?) ON CONFLICT(source, lot, identifier) DO NOTHING`, db.NewID("met"), it.Lot, it.Source, it.Identifier, it.Title,
		nullInt(max(it.PublishYear, 0)), images, nullStr(it.TitleJa)); err != nil {
		return "", err
	}
	err = q.QueryRowContext(ctx, find, it.Source, it.Lot, it.Identifier).Scan(&id) // somebody else may have been first
	return id, err
}

func nullStr(s string) any {
	if s == "" {
		return nil
	}
	return s
}

func nullInt(i int) any {
	if i == 0 {
		return nil
	}
	return i
}

func jsonStr(v any) string {
	b, _ := json.Marshal(v)
	if string(b) == "null" {
		return "[]"
	}
	return string(b)
}

const maxGenres = 20

// SaveDetails writes full provider details, with genres, people, groups and suggestions.
func (s *Store) SaveDetails(ctx context.Context, d media.Details) (string, error) {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return "", err
	}
	defer tx.Rollback()
	id, err := saveDetailsTx(ctx, tx, d, "")
	if err != nil {
		return "", err
	}
	return id, tx.Commit()
}

func saveDetailsTx(ctx context.Context, tx *sql.Tx, d media.Details, createdBy string) (string, error) {
	var id string
	err := tx.QueryRowContext(ctx, `SELECT id FROM metadata WHERE source = ? AND lot = ? AND identifier = ?`, d.Source, d.Lot, d.Identifier).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		id = db.NewID("met")
		_, err = tx.ExecContext(ctx, `INSERT INTO metadata(id, lot, source, identifier, title, created_by_user_id) VALUES (?,?,?,?,?,?)`,
			id, d.Lot, d.Source, d.Identifier, d.Title, nullStr(createdBy))
	}
	if err != nil {
		return "", err
	}
	d.Specifics.Fields = media.CleanFields(d.Lot, false, d.Specifics.Fields)
	spec, _ := json.Marshal(d.Specifics)
	ext, _ := json.Marshal(d.ExternalIDs)
	if d.ExternalIDs == nil {
		ext = []byte("{}")
	}
	var rating any
	if d.ProviderRating > 0 {
		rating = d.ProviderRating
	}
	_, err = tx.ExecContext(ctx, `UPDATE metadata SET title_ja=coalesce(?, title_ja), title=?, original_title=?, description=?, publish_year=?, publish_date=?,
		production_status=?, provider_rating=?, is_nsfw=?, is_partial=0, original_language=?, source_url=?, images=?,
		free_creators=?, specifics=?, external_ids=?, last_updated_on=? WHERE id=?`,
		nullStr(d.TitleJa), d.Title, nullStr(d.OriginalTitle), nullStr(d.Description), nullInt(d.PublishYear), nullStr(d.PublishDate),
		nullStr(d.ProductionStatus), rating, d.IsNSFW, nullStr(d.OriginalLanguage), nullStr(d.SourceURL),
		jsonStr(d.Images), jsonStr(d.FreeCreators), string(spec), string(ext), db.Now(), id)
	if err != nil {
		return "", err
	}

	// genres
	if _, err := tx.ExecContext(ctx, `DELETE FROM metadata_to_genre WHERE metadata_id = ?`, id); err != nil {
		return "", err
	}
	// Some sources return hundreds of tags. Keep the first ones (they come ranked).
	genres := d.Genres
	if len(genres) > maxGenres {
		genres = genres[:maxGenres]
	}
	for _, g := range genres {
		g = strings.TrimSpace(g)
		if g == "" {
			continue
		}
		var gid string
		err := tx.QueryRowContext(ctx, `SELECT id FROM genre WHERE name = ?`, g).Scan(&gid)
		if errors.Is(err, sql.ErrNoRows) {
			gid = db.NewID("gen")
			_, err = tx.ExecContext(ctx, `INSERT INTO genre(id, name) VALUES (?,?)`, gid, g)
		}
		if err != nil {
			return "", err
		}
		tx.ExecContext(ctx, `INSERT OR IGNORE INTO metadata_to_genre(metadata_id, genre_id) VALUES (?,?)`, id, gid)
	}

	// people
	if _, err := tx.ExecContext(ctx, `DELETE FROM metadata_to_person WHERE metadata_id = ?`, id); err != nil {
		return "", err
	}
	for i, p := range d.People {
		if p.Identifier == "" || p.Name == "" {
			continue
		}
		var pid string
		err := tx.QueryRowContext(ctx, `SELECT id FROM person WHERE source = ? AND identifier = ?`, p.Source, p.Identifier).Scan(&pid)
		if errors.Is(err, sql.ErrNoRows) {
			pid = db.NewID("per")
			images := "[]"
			if p.Image != "" {
				images = jsonStr([]string{p.Image})
			}
			_, err = tx.ExecContext(ctx, `INSERT INTO person(id, source, identifier, name, images) VALUES (?,?,?,?,?)`, pid, p.Source, p.Identifier, p.Name, images)
		}
		if err != nil {
			return "", err
		}
		tx.ExecContext(ctx, `INSERT OR IGNORE INTO metadata_to_person(metadata_id, person_id, role, character, idx) VALUES (?,?,?,?,?)`,
			id, pid, p.Role, nullStr(p.Character), i)
	}

	// groups
	if _, err := tx.ExecContext(ctx, `DELETE FROM metadata_to_metadata_group WHERE metadata_id = ?`, id); err != nil {
		return "", err
	}
	for _, g := range d.Groups {
		var gid string
		err := tx.QueryRowContext(ctx, `SELECT id FROM metadata_group WHERE source = ? AND lot = ? AND identifier = ?`, g.Source, d.Lot, g.Identifier).Scan(&gid)
		if errors.Is(err, sql.ErrNoRows) {
			gid = db.NewID("grp")
			_, err = tx.ExecContext(ctx, `INSERT INTO metadata_group(id, lot, source, identifier, title, images) VALUES (?,?,?,?,?,?)`,
				gid, d.Lot, g.Source, g.Identifier, g.Title, jsonStr(g.Images))
		}
		if err != nil {
			return "", err
		}
		tx.ExecContext(ctx, `INSERT OR IGNORE INTO metadata_to_metadata_group(metadata_id, metadata_group_id, part) VALUES (?,?,?)`, id, gid, g.Part)
	}

	// suggestions
	if _, err := tx.ExecContext(ctx, `DELETE FROM metadata_to_metadata WHERE from_metadata_id = ? AND relation = 'suggestion'`, id); err != nil {
		return "", err
	}
	for _, it := range d.Suggestions {
		if it.Lot == "" {
			it.Lot = d.Lot
		}
		if it.Source == "" {
			it.Source = d.Source
		}
		var sid string
		err := tx.QueryRowContext(ctx, `SELECT id FROM metadata WHERE source = ? AND lot = ? AND identifier = ?`, it.Source, it.Lot, it.Identifier).Scan(&sid)
		if errors.Is(err, sql.ErrNoRows) {
			sid = db.NewID("met")
			images := "[]"
			if it.Image != "" {
				images = jsonStr([]string{it.Image})
			}
			_, err = tx.ExecContext(ctx, `INSERT INTO metadata(id, lot, source, identifier, title, publish_year, images, title_ja) VALUES (?,?,?,?,?,?,?,?)`,
				sid, it.Lot, it.Source, it.Identifier, it.Title, nullInt(it.PublishYear), images, nullStr(it.TitleJa))
		}
		if err != nil {
			return "", err
		}
		tx.ExecContext(ctx, `INSERT OR IGNORE INTO metadata_to_metadata(from_metadata_id, to_metadata_id, relation) VALUES (?,?,'suggestion')`, id, sid)
	}
	return id, nil
}

// CreateCustom stores a work entered by hand.
func (s *Store) CreateCustom(ctx context.Context, userID string, d media.Details) (string, error) {
	d.Source = media.Custom
	if d.Identifier == "" {
		d.Identifier = db.NewID("cus")
	}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return "", err
	}
	defer tx.Rollback()
	id, err := saveDetailsTx(ctx, tx, d, userID)
	if err != nil {
		return "", err
	}
	return id, tx.Commit()
}

type Genre struct {
	ID    string
	Name  string
	Count int
}

func (s *Store) MetadataGenres(ctx context.Context, id string) ([]Genre, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT g.id, g.name FROM genre g JOIN metadata_to_genre mg ON mg.genre_id = g.id WHERE mg.metadata_id = ? ORDER BY g.name`, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Genre
	for rows.Next() {
		var g Genre
		rows.Scan(&g.ID, &g.Name)
		out = append(out, g)
	}
	return out, rows.Err()
}

type Credit struct {
	PersonID  string
	Name      string
	Image     string
	Role      string
	Character string
}

func (s *Store) MetadataPeople(ctx context.Context, id string) ([]Credit, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT p.id, p.name, p.images, mp.role, coalesce(mp.character,'')
		FROM metadata_to_person mp JOIN person p ON p.id = mp.person_id WHERE mp.metadata_id = ? ORDER BY mp.idx`, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Credit
	for rows.Next() {
		var c Credit
		var images string
		rows.Scan(&c.PersonID, &c.Name, &images, &c.Role, &c.Character)
		var imgs []string
		json.Unmarshal([]byte(images), &imgs)
		if len(imgs) > 0 {
			c.Image = imgs[0]
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

type GroupLink struct {
	ID    string
	Title string
	Part  int
}

func (s *Store) MetadataGroups(ctx context.Context, id string) ([]GroupLink, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT g.id, g.title, mg.part FROM metadata_group g
		JOIN metadata_to_metadata_group mg ON mg.metadata_group_id = g.id WHERE mg.metadata_id = ?`, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []GroupLink
	for rows.Next() {
		var g GroupLink
		rows.Scan(&g.ID, &g.Title, &g.Part)
		out = append(out, g)
	}
	return out, rows.Err()
}

func (s *Store) Suggestions(ctx context.Context, id string) ([]*Metadata, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT to_metadata_id FROM metadata_to_metadata WHERE from_metadata_id = ? AND relation = 'suggestion'`, id)
	if err != nil {
		return nil, err
	}
	var ids []string
	for rows.Next() {
		var x string
		rows.Scan(&x)
		ids = append(ids, x)
	}
	rows.Close()
	return s.MetadataMany(ctx, ids)
}
