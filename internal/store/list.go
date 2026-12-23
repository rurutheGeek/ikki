package store

import (
	"context"
	"encoding/json"
	"strings"

	"github.com/rurutheGeek/ikki/internal/db"
	"github.com/rurutheGeek/ikki/internal/media"
)

type ListFilter struct {
	Lot        media.Lot // "" for every kind
	Query      string
	State      string // "", in_progress, on_a_hold, dropped, completed, unseen
	Rated      string // "", rated, unrated
	Genre      string // genre id
	Collection string
	Sort       string // last_updated | title | release_date | rating | times_seen | last_seen | time_spent
	Desc       bool
	Limit      int
	Offset     int
}

// UserMediaItem is a row in "my media".
type UserMediaItem struct {
	Metadata  *Metadata
	State     string
	Progress  float64
	TimesSeen int
	Rating    *float64
	LastSeen  string
	Lists     []ListTag // the collections it is in, except those that repeat the state
	Memo      string    // private; only filled by AddMemos and CardMarks
	Position  SeenExtra // of the latest entry; only filled by InProgress and CardMarks
	Minutes   int       // of the latest entry; only filled by InProgress and CardMarks
}

// ListTag names a collection. System is set for the default ones.
type ListTag struct{ ID, Name, System string }

// UserMedia lists works a user interacted with.
func (s *Store) UserMedia(ctx context.Context, userID string, f ListFilter) ([]UserMediaItem, int, error) {
	if f.Limit <= 0 {
		f.Limit = 30
	}
	where := []string{"ue.user_id = ?", "ue.entity_lot = 'metadata'"}
	args := []any{userID}
	if f.Lot != "" {
		where = append(where, "m.lot = ?")
		args = append(args, f.Lot)
	}
	if q := strings.TrimSpace(f.Query); q != "" {
		where = append(where, "(m.title LIKE ? OR m.original_title LIKE ? OR m.title_ja LIKE ?)")
		args = append(args, "%"+q+"%", "%"+q+"%", "%"+q+"%")
	}
	switch f.State {
	case "unseen":
		where = append(where, "ls.state IS NULL")
	case "in_progress", "on_a_hold", "dropped", "completed":
		where = append(where, "ls.state = ?")
		args = append(args, f.State)
	}
	switch f.Rated {
	case "rated":
		where = append(where, "rv.rating IS NOT NULL")
	case "unrated":
		where = append(where, "rv.rating IS NULL")
	}
	if f.Genre != "" {
		where = append(where, "EXISTS(SELECT 1 FROM metadata_to_genre g WHERE g.metadata_id = m.id AND g.genre_id = ?)")
		args = append(args, f.Genre)
	}
	if f.Collection != "" {
		where = append(where, "EXISTS(SELECT 1 FROM collection_entity ce WHERE ce.collection_id = ? AND ce.entity_lot = 'metadata' AND ce.entity_id = m.id)")
		args = append(args, f.Collection)
	}
	order := map[string]string{
		"title":        titleExpr(ctx) + " COLLATE NOCASE",
		"release_date": "coalesce(m.publish_date, m.publish_year)",
		"rating":       "rv.rating",
		"times_seen":   "coalesce(sc.n,0)",
		"last_seen":    "ls.last_updated_on",
		"time_spent":   "ts.n",
	}[f.Sort]
	if order == "" {
		order = "ue.last_updated_on"
		f.Desc = true
	}
	dir := " ASC"
	if f.Desc {
		dir = " DESC"
	}
	from := ` FROM user_to_entity ue JOIN metadata m ON m.id = ue.entity_id
		LEFT JOIN (SELECT metadata_id, state, progress, last_updated_on, row_number() OVER (PARTITION BY metadata_id ORDER BY last_updated_on DESC) rn
			FROM seen WHERE user_id = ?) ls ON ls.metadata_id = m.id AND ls.rn = 1
		LEFT JOIN (SELECT metadata_id, count(*) n FROM seen WHERE user_id = ? AND state = 'completed' GROUP BY metadata_id) sc ON sc.metadata_id = m.id
		LEFT JOIN (SELECT entity_id, rating, row_number() OVER (PARTITION BY entity_id ORDER BY posted_on DESC) rn
			FROM review WHERE user_id = ? AND entity_lot = 'metadata' AND rating IS NOT NULL) rv ON rv.entity_id = m.id AND rv.rn = 1
		LEFT JOIN (SELECT metadata_id, sum(manual_time_spent_minutes) n FROM seen WHERE user_id = ? GROUP BY metadata_id) ts ON ts.metadata_id = m.id
		WHERE ` + strings.Join(where, " AND ")
	fullArgs := append([]any{userID, userID, userID, userID}, args...)
	var total int
	if err := s.DB.QueryRowContext(ctx, `SELECT count(*)`+from, fullArgs...).Scan(&total); err != nil {
		return nil, 0, err
	}
	rows, err := s.DB.QueryContext(ctx, `SELECT m.id, coalesce(ls.state,''), coalesce(ls.progress,0), coalesce(sc.n,0), rv.rating, coalesce(ls.last_updated_on,'')`+
		from+` ORDER BY `+order+` IS NULL, `+order+dir+` LIMIT ? OFFSET ?`, append(fullArgs, f.Limit, f.Offset)...)
	if err != nil {
		return nil, 0, err
	}
	var items []UserMediaItem
	var ids []string
	for rows.Next() {
		var it UserMediaItem
		var id string
		var rating *float64
		rows.Scan(&id, &it.State, &it.Progress, &it.TimesSeen, &rating, &it.LastSeen)
		it.Rating = rating
		ids = append(ids, id)
		items = append(items, it)
	}
	rows.Close()
	ms, err := s.MetadataMany(ctx, ids)
	if err != nil {
		return nil, 0, err
	}
	for i := range items {
		items[i].Metadata = ms[i]
	}
	if err := s.addListTags(ctx, userID, ids, items); err != nil {
		return nil, 0, err
	}
	return items, total, nil
}

// addListTags fills in Lists. ids are the works of items, in the same order.
func (s *Store) addListTags(ctx context.Context, userID string, ids []string, items []UserMediaItem) error {
	if len(ids) == 0 {
		return nil
	}
	args := []any{userID, userID}
	for _, id := range ids {
		args = append(args, id)
	}
	rows, err := s.DB.QueryContext(ctx, `SELECT e.entity_id, c.id, c.name, coalesce(c.system_name,'') FROM collection_entity e JOIN collection c ON c.id = e.collection_id
		WHERE (c.user_id = ? OR c.id IN (SELECT collection_id FROM collection_collaborator WHERE user_id = ?))
		AND coalesce(c.system_name,'') NOT IN ('in_progress','completed')
		AND e.entity_lot = 'metadata' AND e.entity_id IN (?`+strings.Repeat(",?", len(ids)-1)+`)
		ORDER BY c.system_name IS NULL, c.created_on, c.id`, args...)
	if err != nil {
		return err
	}
	defer rows.Close()
	byID := map[string][]ListTag{}
	for rows.Next() {
		var id string
		var t ListTag
		if err := rows.Scan(&id, &t.ID, &t.Name, &t.System); err != nil {
			return err
		}
		byID[id] = append(byID[id], t)
	}
	for i, id := range ids {
		items[i].Lists = byID[id]
	}
	return rows.Err()
}

// InProgress returns works the user is in the middle of, newest first.
func (s *Store) InProgress(ctx context.Context, userID string, limit int) ([]UserMediaItem, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT metadata_id, state, progress, last_updated_on, extra, coalesce(manual_time_spent_minutes,0) FROM (
		SELECT metadata_id, state, progress, last_updated_on, extra, manual_time_spent_minutes, row_number() OVER (PARTITION BY metadata_id ORDER BY last_updated_on DESC) rn
		FROM seen WHERE user_id = ?) WHERE rn = 1 AND state = 'in_progress' ORDER BY last_updated_on DESC LIMIT ?`, userID, limit)
	if err != nil {
		return nil, err
	}
	var items []UserMediaItem
	var ids []string
	for rows.Next() {
		var it UserMediaItem
		var id, extra string
		rows.Scan(&id, &it.State, &it.Progress, &it.LastSeen, &extra, &it.Minutes)
		json.Unmarshal([]byte(extra), &it.Position)
		ids = append(ids, id)
		items = append(items, it)
	}
	rows.Close()
	ms, err := s.MetadataMany(ctx, ids)
	if err != nil {
		return nil, err
	}
	for i := range items {
		if i < len(ms) {
			items[i].Metadata = ms[i]
		}
	}
	return items, nil
}

// LatestSeen returns the most recent consumption of a work by a user, or nil.
func (s *Store) LatestSeen(ctx context.Context, userID, metadataID string) *Seen {
	x, err := scanSeen(s.DB.QueryRowContext(ctx, `SELECT `+seenCols+` FROM seen WHERE user_id = ? AND metadata_id = ? ORDER BY last_updated_on DESC LIMIT 1`, userID, metadataID))
	if err != nil {
		return nil
	}
	return x
}

type Summary struct {
	Lot       media.Lot
	Count     int
	Completed int
	Minutes   int
}

// Summaries counts per lot for the dashboard.
func (s *Store) Summaries(ctx context.Context, userID string) ([]Summary, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT m.lot, count(DISTINCT ue.entity_id),
		count(DISTINCT CASE WHEN EXISTS(SELECT 1 FROM seen x WHERE x.user_id = ue.user_id AND x.metadata_id = m.id AND x.state = 'completed') THEN m.id END)
		FROM user_to_entity ue JOIN metadata m ON m.id = ue.entity_id WHERE ue.user_id = ? AND ue.entity_lot = 'metadata' GROUP BY m.lot`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Summary
	for rows.Next() {
		var x Summary
		rows.Scan(&x.Lot, &x.Count, &x.Completed)
		out = append(out, x)
	}
	return out, rows.Err()
}

type UpcomingItem struct {
	Metadata *Metadata
	Date     string
	Extra    string
}

// Upcoming returns calendar events for works the user monitors or is watching.
func (s *Store) Upcoming(ctx context.Context, userID string, limit int) ([]UpcomingItem, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT ce.metadata_id, ce.date, ce.extra FROM calendar_event ce
		WHERE ce.date >= ? AND ce.metadata_id IN (SELECT entity_id FROM user_to_entity WHERE user_id = ? AND entity_lot = 'metadata')
		ORDER BY ce.date LIMIT ?`, db.Now()[:10], userID, limit)
	if err != nil {
		return nil, err
	}
	var out []UpcomingItem
	var ids []string
	for rows.Next() {
		var u UpcomingItem
		var id string
		rows.Scan(&id, &u.Date, &u.Extra)
		ids = append(ids, id)
		out = append(out, u)
	}
	rows.Close()
	ms, _ := s.MetadataMany(ctx, ids)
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

func (s *Store) Genres(ctx context.Context, limit, offset int, q string) ([]Genre, int, error) {
	var total int
	like := "%" + q + "%"
	s.DB.QueryRowContext(ctx, `SELECT count(*) FROM genre WHERE name LIKE ?`, like).Scan(&total)
	rows, err := s.DB.QueryContext(ctx, `SELECT g.id, g.name, count(mg.metadata_id) n FROM genre g LEFT JOIN metadata_to_genre mg ON mg.genre_id = g.id
		WHERE g.name LIKE ? GROUP BY g.id ORDER BY n DESC, g.name LIMIT ? OFFSET ?`, like, limit, offset)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	var out []Genre
	for rows.Next() {
		var g Genre
		rows.Scan(&g.ID, &g.Name, &g.Count)
		out = append(out, g)
	}
	return out, total, rows.Err()
}
