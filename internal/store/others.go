package store

import (
	"context"
	"strings"

	"github.com/rurutheGeek/ikki/internal/media"
)

// OtherRating is somebody else's public rating of a work.
type OtherRating struct {
	UserID   string  `json:"user_id"`
	UserName string  `json:"user"`
	Rating   float64 `json:"rating"` // 0..100
}

// AddOthers fills in Others: each other person's latest public rating.
func (s *Store) AddOthers(ctx context.Context, viewerID string, works []*Metadata) error {
	byID := map[string][]*Metadata{}
	args := []any{viewerID}
	for _, m := range works {
		if m == nil || m.ID == "" {
			continue
		}
		if len(byID[m.ID]) == 0 {
			args = append(args, m.ID)
		}
		m.Others = nil
		byID[m.ID] = append(byID[m.ID], m)
	}
	if len(byID) == 0 {
		return nil
	}
	rows, err := s.DB.QueryContext(ctx, `SELECT x.entity_id, x.user_id, u.name, x.rating FROM (
			SELECT entity_id, user_id, rating, row_number() OVER (PARTITION BY user_id, entity_id ORDER BY posted_on DESC) rn FROM review
			WHERE entity_lot = 'metadata' AND rating IS NOT NULL AND visibility = 'public' AND user_id <> ?
			AND entity_id IN (?`+strings.Repeat(",?", len(byID)-1)+`)) x
		JOIN user u ON u.id = x.user_id WHERE x.rn = 1 ORDER BY u.created_on, u.id`, args...)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var id string
		var o OtherRating
		if err := rows.Scan(&id, &o.UserID, &o.UserName, &o.Rating); err != nil {
			return err
		}
		for _, m := range byID[id] {
			m.Others = append(m.Others, o)
		}
	}
	return rows.Err()
}

// Cards returns what the cards of works show for a user, in the same order.
func (s *Store) Cards(ctx context.Context, userID string, works []*Metadata) ([]UserMediaItem, error) {
	out := make([]UserMediaItem, 0, len(works))
	for _, m := range works {
		it, err := s.CardMarks(ctx, userID, m.ID)
		if err != nil {
			return nil, err
		}
		it.Metadata = m
		out = append(out, it)
	}
	return out, s.AddOthers(ctx, userID, works)
}

// RatedFilter narrows down what one person reviewed.
type RatedFilter struct {
	Lot           media.Lot // "" for every kind
	Unrecorded    bool      // only works the viewer has no history and no rating of
	ByRating      bool      // best first instead of newest first
	Limit, Offset int
}

// RatedWork is a work somebody reviewed.
type RatedWork struct {
	Metadata *Metadata
	Rating   *float64
	PostedOn string
}

// RatedWorks lists the works a person reviewed, as far as viewer may see: the
// public reviews, or all of them when it is their own list.
func (s *Store) RatedWorks(ctx context.Context, viewerID, userID string, f RatedFilter) ([]RatedWork, int, error) {
	if f.Limit <= 0 {
		f.Limit = 30
	}
	from := ` FROM (SELECT entity_id, rating, posted_on, row_number() OVER (PARTITION BY entity_id ORDER BY rating IS NULL, posted_on DESC) rn
			FROM review WHERE entity_lot = 'metadata' AND user_id = ? AND (user_id = ? OR visibility = 'public')) r
		JOIN metadata m ON m.id = r.entity_id WHERE r.rn = 1`
	args := []any{userID, viewerID}
	if f.Lot != "" {
		from += ` AND m.lot = ?`
		args = append(args, f.Lot)
	}
	if f.Unrecorded {
		from += ` AND NOT EXISTS (SELECT 1 FROM seen x WHERE x.user_id = ? AND x.metadata_id = m.id)
			AND NOT EXISTS (SELECT 1 FROM review x WHERE x.user_id = ? AND x.entity_lot = 'metadata' AND x.entity_id = m.id AND x.rating IS NOT NULL)`
		args = append(args, viewerID, viewerID)
	}
	var total int
	if err := s.DB.QueryRowContext(ctx, `SELECT count(*)`+from, args...).Scan(&total); err != nil {
		return nil, 0, err
	}
	order := `r.posted_on DESC, m.id`
	if f.ByRating {
		order = `r.rating IS NULL, r.rating DESC, ` + order
	}
	rows, err := s.DB.QueryContext(ctx, `SELECT m.id, r.rating, r.posted_on`+from+` ORDER BY `+order+` LIMIT ? OFFSET ?`,
		append(args, f.Limit, f.Offset)...)
	if err != nil {
		return nil, 0, err
	}
	var out []RatedWork
	var ids []string
	for rows.Next() {
		var x RatedWork
		var id string
		if err := rows.Scan(&id, &x.Rating, &x.PostedOn); err != nil {
			rows.Close()
			return nil, 0, err
		}
		ids = append(ids, id)
		out = append(out, x)
	}
	rows.Close()
	ms, err := s.MetadataMany(ctx, ids)
	if err != nil {
		return nil, 0, err
	}
	for i := range out {
		out[i].Metadata = ms[i]
	}
	return out, total, nil
}

// RatedLots are the kinds a person reviewed, as far as viewer may see, the most
// frequent first.
func (s *Store) RatedLots(ctx context.Context, viewerID, userID string) ([]media.Lot, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT m.lot FROM review r JOIN metadata m ON m.id = r.entity_id
		WHERE r.entity_lot = 'metadata' AND r.user_id = ? AND (r.user_id = ? OR r.visibility = 'public')
		GROUP BY m.lot ORDER BY count(DISTINCT m.id) DESC, m.lot`, userID, viewerID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []media.Lot
	for rows.Next() {
		var l media.Lot
		if err := rows.Scan(&l); err != nil {
			return nil, err
		}
		out = append(out, l)
	}
	return out, rows.Err()
}
