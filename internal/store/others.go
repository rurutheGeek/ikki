package store

import (
	"context"
	"database/sql"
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

// ReviewFilter narrows down the reviews of a person, or their works.
type ReviewFilter struct {
	Lot        media.Lot // "" for every kind
	Stars      string    // 1 to 5, or "none" for a review without a rating
	Genre      string    // genre id
	Query      string    // in the title
	Unrecorded bool      // only works the viewer has no history and no rating of
	Sort       string    // "" newest | rating | lowest | title
}

// Is reports whether the filter leaves anything out.
func (f ReviewFilter) Is() bool { f.Sort = ""; return f != ReviewFilter{} }

// where adds conditions to a query with a review r and its work m.
func (f ReviewFilter) where(viewerID string) (q string, args []any) {
	add := func(cond string, xs ...any) {
		q += " AND " + cond
		args = append(args, xs...)
	}
	if f.Lot != "" {
		add(`m.lot = ?`, f.Lot)
	}
	switch f.Stars {
	case "none":
		add(`r.rating IS NULL`)
	case "1", "2", "3", "4", "5":
		n := int(f.Stars[0] - '0')
		add(`r.rating <= ?`, n*20)
		if n > 1 {
			add(`r.rating > ?`, (n-1)*20)
		}
	}
	if f.Genre != "" {
		add(`EXISTS(SELECT 1 FROM metadata_to_genre g WHERE g.metadata_id = m.id AND g.genre_id = ?)`, f.Genre)
	}
	if t := strings.TrimSpace(f.Query); t != "" {
		add(`(m.title LIKE ? OR m.original_title LIKE ? OR m.title_ja LIKE ?)`, "%"+t+"%", "%"+t+"%", "%"+t+"%")
	}
	if f.Unrecorded {
		add(`NOT EXISTS (SELECT 1 FROM seen x WHERE x.user_id = ? AND x.metadata_id = m.id)`, viewerID)
		add(`NOT EXISTS (SELECT 1 FROM review x WHERE x.user_id = ? AND x.entity_lot = 'metadata' AND x.entity_id = m.id AND x.rating IS NOT NULL)`, viewerID)
	}
	return q, args
}

func (f ReviewFilter) order(ctx context.Context) string {
	const newest = `r.posted_on DESC, m.id`
	switch f.Sort {
	case "rating":
		return `r.rating IS NULL, r.rating DESC, ` + newest
	case "lowest":
		return `r.rating IS NULL, r.rating, ` + newest
	case "title":
		return titleExpr(ctx) + ` COLLATE NOCASE, ` + newest
	}
	return newest
}

// RatedFilter is a part of the works a person reviewed.
type RatedFilter struct {
	ReviewFilter
	Limit, Offset int
}

// RatedWork is a work somebody reviewed.
type RatedWork struct {
	Metadata *Metadata
	Rating   *float64
	PostedOn string
}

// reviewedWorks are the works of a person (first ?) with the one review of each
// that counts, as far as somebody (second ?) may see: the latest with a rating.
const reviewedWorks = `(SELECT entity_id, rating, posted_on, row_number() OVER (PARTITION BY entity_id ORDER BY rating IS NULL, posted_on DESC) rn
		FROM review WHERE entity_lot = 'metadata' AND user_id = ? AND (user_id = ? OR visibility = 'public')) r
	JOIN metadata m ON m.id = r.entity_id`

// RatedWorks lists the works a person reviewed, as far as viewer may see: the
// public reviews, or all of them when it is their own list.
func (s *Store) RatedWorks(ctx context.Context, viewerID, userID string, f RatedFilter) ([]RatedWork, int, error) {
	if f.Limit <= 0 {
		f.Limit = 30
	}
	where, args := f.where(viewerID)
	from := ` FROM ` + reviewedWorks + ` WHERE r.rn = 1` + where
	args = append([]any{userID, viewerID}, args...)
	var total int
	if err := s.DB.QueryRowContext(ctx, `SELECT count(*)`+from, args...).Scan(&total); err != nil {
		return nil, 0, err
	}
	rows, err := s.DB.QueryContext(ctx, `SELECT m.id, r.rating, r.posted_on`+from+` ORDER BY `+f.order(ctx)+` LIMIT ? OFFSET ?`,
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

// LotCount is how many works or reviews are of a kind.
type LotCount struct {
	Lot   media.Lot `json:"lot"`
	Count int       `json:"count"`
}

// ReviewSummary is what a person reviewed, in numbers.
type ReviewSummary struct {
	Works   int        // reviewed works, with or without a rating
	Rated   int        // of them with a rating
	Average *float64   // 0..100
	Stars   [5]int     // works with 1 to 5 stars
	Texts   int        // reviews that say something
	ByLot   []LotCount // the works, the most frequent kind first
	TextLot []LotCount // the reviews that say something
}

// ReviewSummary counts what a person reviewed, as far as viewer may see.
func (s *Store) ReviewSummary(ctx context.Context, viewerID, userID string) (*ReviewSummary, error) {
	out := &ReviewSummary{}
	rows, err := s.DB.QueryContext(ctx, `SELECT min(5, max(1, CAST((r.rating + 19.999) / 20 AS INTEGER))) AS stars, count(*), sum(r.rating)
		FROM `+reviewedWorks+` WHERE r.rn = 1 GROUP BY stars`, userID, viewerID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var sum float64
	for rows.Next() {
		var stars, total sql.NullFloat64
		var n int
		if err := rows.Scan(&stars, &n, &total); err != nil {
			return nil, err
		}
		out.Works += n
		if stars.Valid {
			out.Stars[int(stars.Float64)-1] = n
			out.Rated += n
			sum += total.Float64
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	rows.Close()
	if out.Rated > 0 {
		avg := sum / float64(out.Rated)
		out.Average = &avg
	}
	if out.ByLot, err = s.lotCounts(ctx, `SELECT m.lot, count(*) FROM `+reviewedWorks+` WHERE r.rn = 1 GROUP BY m.lot ORDER BY count(*) DESC, m.lot`, userID, viewerID); err != nil {
		return nil, err
	}
	f := FeedFilter{UserID: userID, WithText: true}
	where, args := f.where(viewerID)
	if out.TextLot, err = s.lotCounts(ctx, `SELECT m.lot, count(*) FROM review r JOIN metadata m ON m.id = r.entity_id`+where+` GROUP BY m.lot ORDER BY count(*) DESC, m.lot`, args...); err != nil {
		return nil, err
	}
	for _, l := range out.TextLot {
		out.Texts += l.Count
	}
	return out, nil
}

func (s *Store) lotCounts(ctx context.Context, q string, args ...any) ([]LotCount, error) {
	rows, err := s.DB.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []LotCount
	for rows.Next() {
		var l LotCount
		if err := rows.Scan(&l.Lot, &l.Count); err != nil {
			return nil, err
		}
		out = append(out, l)
	}
	return out, rows.Err()
}

// ReviewedGenres are the genres of the works a person reviewed, as far as
// viewer may see, the most frequent first.
func (s *Store) ReviewedGenres(ctx context.Context, viewerID, userID string) ([]Genre, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT g.id, g.name, count(*) FROM `+reviewedWorks+`
		JOIN metadata_to_genre mg ON mg.metadata_id = m.id JOIN genre g ON g.id = mg.genre_id
		WHERE r.rn = 1 GROUP BY g.id ORDER BY count(*) DESC, g.name`, userID, viewerID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Genre
	for rows.Next() {
		var g Genre
		if err := rows.Scan(&g.ID, &g.Name, &g.Count); err != nil {
			return nil, err
		}
		out = append(out, g)
	}
	return out, rows.Err()
}

// LibraryGenres are the genres of the works of a kind in a user's library, the
// most frequent first.
func (s *Store) LibraryGenres(ctx context.Context, userID string, lot media.Lot) ([]Genre, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT g.id, g.name, count(*) FROM user_to_entity ue JOIN metadata m ON m.id = ue.entity_id
		JOIN metadata_to_genre mg ON mg.metadata_id = m.id JOIN genre g ON g.id = mg.genre_id
		WHERE ue.user_id = ? AND ue.entity_lot = 'metadata' AND m.lot = ? GROUP BY g.id ORDER BY count(*) DESC, g.name`, userID, lot)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Genre
	for rows.Next() {
		var g Genre
		if err := rows.Scan(&g.ID, &g.Name, &g.Count); err != nil {
			return nil, err
		}
		out = append(out, g)
	}
	return out, rows.Err()
}
