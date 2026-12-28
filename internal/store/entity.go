package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"

	"github.com/rurutheGeek/ikki/internal/db"
	"github.com/rurutheGeek/ikki/internal/media"
)

type Group struct {
	ID          string
	Lot         media.Lot
	Source      media.Source
	Identifier  string
	Title       string
	Description string
	Parts       int
	Images      []string
	SourceURL   string
	IsPartial   bool
}

func (s *Store) Group(ctx context.Context, id string) (*Group, error) {
	var g Group
	var images string
	err := s.DB.QueryRowContext(ctx, `SELECT id, lot, source, identifier, title, coalesce(description,''), parts, images,
		coalesce(source_url,''), is_partial FROM metadata_group WHERE id = ?`, id).Scan(&g.ID, &g.Lot, &g.Source, &g.Identifier,
		&g.Title, &g.Description, &g.Parts, &images, &g.SourceURL, &g.IsPartial)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, media.ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	json.Unmarshal([]byte(images), &g.Images)
	return &g, nil
}

func (s *Store) SaveGroupDetails(ctx context.Context, id string, d media.GroupDetails) error {
	_, err := s.DB.ExecContext(ctx, `UPDATE metadata_group SET title=?, description=?, images=?, source_url=?, parts=?, is_partial=0, last_updated_on=? WHERE id=?`,
		d.Title, nullStr(d.Description), jsonStr(d.Images), nullStr(d.SourceURL), len(d.Items), db.Now(), id)
	if err != nil {
		return err
	}
	for i, it := range d.Items {
		if it.Lot == "" {
			it.Lot = d.Lot
		}
		if it.Source == "" {
			it.Source = d.Source
		}
		mid, err := s.EnsurePartial(ctx, it)
		if err != nil {
			return err
		}
		s.DB.ExecContext(ctx, `INSERT OR IGNORE INTO metadata_to_metadata_group(metadata_id, metadata_group_id, part) VALUES (?,?,?)`, mid, id, i+1)
	}
	return nil
}

func (s *Store) GroupItems(ctx context.Context, id string) ([]*Metadata, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT metadata_id FROM metadata_to_metadata_group WHERE metadata_group_id = ? ORDER BY part`, id)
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

type Person struct {
	ID          string
	Source      media.Source
	Identifier  string
	Name        string
	Description string
	Gender      string
	BirthDate   string
	DeathDate   string
	Place       string
	Website     string
	Images      []string
	SourceURL   string
	IsPartial   bool

	LastUpdatedOn string
}

func (s *Store) Person(ctx context.Context, id string) (*Person, error) {
	var p Person
	var images string
	err := s.DB.QueryRowContext(ctx, `SELECT id, source, identifier, name, coalesce(description,''), coalesce(gender,''),
		coalesce(birth_date,''), coalesce(death_date,''), coalesce(place,''), coalesce(website,''), images, coalesce(source_url,''), is_partial, last_updated_on
		FROM person WHERE id = ?`, id).Scan(&p.ID, &p.Source, &p.Identifier, &p.Name, &p.Description, &p.Gender, &p.BirthDate,
		&p.DeathDate, &p.Place, &p.Website, &images, &p.SourceURL, &p.IsPartial, &p.LastUpdatedOn)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, media.ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	json.Unmarshal([]byte(images), &p.Images)
	return &p, nil
}

func (s *Store) SavePersonDetails(ctx context.Context, id string, d media.PersonDetails) error {
	_, err := s.DB.ExecContext(ctx, `UPDATE person SET name=?, description=?, gender=?, birth_date=?, death_date=?, place=?, website=?,
		images=?, source_url=?, is_partial=0, last_updated_on=? WHERE id=?`, d.Name, nullStr(d.Description), nullStr(d.Gender),
		nullStr(d.BirthDate), nullStr(d.DeathDate), nullStr(d.Place), nullStr(d.Website), jsonStr(d.Images), nullStr(d.SourceURL), db.Now(), id)
	if err != nil {
		return err
	}
	// a company can have thousands of works, and most were there the last time
	have, err := s.personCredits(ctx, id)
	if err != nil {
		return err
	}
	// together, because each commit takes a while, but not all at once: others write, too
	const together = 200
	for from := 0; from < len(d.Works); from += together {
		if err := s.saveWorks(ctx, id, d.Works[from:min(from+together, len(d.Works))], from, have); err != nil {
			return err
		}
	}
	return nil
}

func (s *Store) saveWorks(ctx context.Context, personID string, works []media.PersonWork, from int, have map[string]int) error {
	var tx *sql.Tx
	for i, w := range works {
		if year, ok := have[creditKey(w.Item, w.Role)]; ok && (year > 0 || w.Item.PublishYear == 0) {
			continue
		}
		if tx == nil {
			var err error
			if tx, err = s.DB.BeginTx(ctx, nil); err != nil {
				return err
			}
			defer tx.Rollback()
		}
		mid, err := ensurePartial(ctx, tx, w.Item)
		if err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `INSERT OR IGNORE INTO metadata_to_person(metadata_id, person_id, role, character, idx) VALUES (?,?,?,?,?)`,
			mid, personID, w.Role, nullStr(w.Character), 1000+from+i); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `UPDATE metadata SET publish_year = ? WHERE id = ? AND is_partial = 1 AND publish_year IS NULL`, nullInt(w.Item.PublishYear), mid); err != nil {
			return err
		}
	}
	if tx == nil {
		return nil
	}
	return tx.Commit()
}

func creditKey(it media.SearchItem, role string) string {
	return string(it.Source) + "\x00" + string(it.Lot) + "\x00" + it.Identifier + "\x00" + role
}

// personCredits are the works of a person that are stored, with their years.
func (s *Store) personCredits(ctx context.Context, id string) (map[string]int, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT m.source, m.lot, m.identifier, mp.role, coalesce(m.publish_year, 0)
		FROM metadata_to_person mp JOIN metadata m ON m.id = mp.metadata_id WHERE mp.person_id = ?`, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]int{}
	for rows.Next() {
		var it media.SearchItem
		var role string
		var year int
		if err := rows.Scan(&it.Source, &it.Lot, &it.Identifier, &role, &year); err != nil {
			return nil, err
		}
		out[creditKey(it, role)] = year
	}
	return out, rows.Err()
}

type PersonWork struct {
	Metadata  *Metadata
	Role      string
	Character string
}

func (s *Store) PersonWorks(ctx context.Context, id string) ([]PersonWork, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT mp.metadata_id, mp.role, coalesce(mp.character,'') FROM metadata_to_person mp
		JOIN metadata m ON m.id = mp.metadata_id WHERE mp.person_id = ? ORDER BY coalesce(m.publish_year, 0) DESC`, id)
	if err != nil {
		return nil, err
	}
	var out []PersonWork
	var ids []string
	for rows.Next() {
		var w PersonWork
		var mid string
		rows.Scan(&mid, &w.Role, &w.Character)
		ids = append(ids, mid)
		out = append(out, w)
	}
	rows.Close()
	ms, err := s.MetadataMany(ctx, uniq(ids))
	if err != nil {
		return nil, err
	}
	byID := map[string]*Metadata{}
	for _, m := range ms {
		byID[m.ID] = m
	}
	res := out[:0]
	for i := range out {
		if m := byID[ids[i]]; m != nil {
			out[i].Metadata = m
			res = append(res, out[i])
		}
	}
	return res, nil
}

func (s *Store) GenreItems(ctx context.Context, id string, limit, offset int) (*Genre, []*Metadata, int, error) {
	var g Genre
	err := s.DB.QueryRowContext(ctx, `SELECT id, name FROM genre WHERE id = ?`, id).Scan(&g.ID, &g.Name)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil, 0, media.ErrNotFound
	}
	if err != nil {
		return nil, nil, 0, err
	}
	var total int
	s.DB.QueryRowContext(ctx, `SELECT count(*) FROM metadata_to_genre WHERE genre_id = ?`, id).Scan(&total)
	rows, err := s.DB.QueryContext(ctx, `SELECT mg.metadata_id FROM metadata_to_genre mg JOIN metadata m ON m.id = mg.metadata_id
		WHERE mg.genre_id = ? ORDER BY `+titleExpr(ctx)+` COLLATE NOCASE LIMIT ? OFFSET ?`, id, limit, offset)
	if err != nil {
		return nil, nil, 0, err
	}
	var ids []string
	for rows.Next() {
		var x string
		rows.Scan(&x)
		ids = append(ids, x)
	}
	rows.Close()
	ms, err := s.MetadataMany(ctx, ids)
	return &g, ms, total, err
}
