package store

import (
	"context"
	"strings"

	"github.com/rurutheGeek/ikki/internal/media"
)

// SuggestFilter narrows down suggestions.
type SuggestFilter struct {
	Lot           media.Lot   // "" for every kind
	Without       []media.Lot // kinds to leave out
	NoNSFW        bool
	Limit, Offset int
}

// SuggestedWork is a work the user has not recorded, with what speaks for it
// the most: a work the user liked, or somebody who liked this one.
type SuggestedWork struct {
	Metadata *Metadata
	Score    float64
	Because  *Metadata    // nil when it is a person
	Person   *OtherRating // nil when it is a work
}

// SuggestedWorks lists works the user may like, best first: those the sources
// name as similar to the works the user liked, and those that others on this
// server rated well. Works somebody disliked count against theirs. more tells
// whether there are any after these.
func (s *Store) SuggestedWorks(ctx context.Context, userID string, f SuggestFilter) (out []SuggestedWork, more bool, err error) {
	if f.Limit <= 0 {
		f.Limit = 30
	}
	args := []any{userID, userID, userID, userID}
	where := ""
	if f.Lot != "" {
		where += ` AND m.lot = ?`
		args = append(args, f.Lot)
	}
	if len(f.Without) > 0 {
		where += ` AND m.lot NOT IN (?` + strings.Repeat(",?", len(f.Without)-1) + `)`
		for _, l := range f.Without {
			args = append(args, l)
		}
	}
	if f.NoNSFW {
		where += ` AND m.is_nsfw = 0`
	}
	// work, person and pos are of the row with the largest w: SQLite takes the
	// other columns from the row that max() found. Some sources name a hundred
	// similar works, others five: each further one that is there because of the
	// same work counts for less, so that one work does not fill the page.
	rows, err := s.DB.QueryContext(ctx, `WITH
		rated AS (SELECT entity_id, rating, row_number() OVER (PARTITION BY entity_id ORDER BY posted_on DESC) rn
			FROM review WHERE user_id = ? AND entity_lot = 'metadata' AND rating IS NOT NULL),
		latest AS (SELECT metadata_id, state, row_number() OVER (PARTITION BY metadata_id ORDER BY last_updated_on DESC) rn
			FROM seen WHERE user_id = ?),
		mine AS MATERIALIZED (SELECT ue.entity_id id, CASE WHEN r.rating IS NOT NULL THEN (r.rating - 50) / 50.0
				WHEN l.state = 'dropped' THEN -0.5 WHEN l.state = 'on_a_hold' THEN 0.0 WHEN l.state IS NOT NULL THEN 0.3 ELSE 0.1 END w
			FROM user_to_entity ue LEFT JOIN rated r ON r.entity_id = ue.entity_id AND r.rn = 1
			LEFT JOIN latest l ON l.metadata_id = ue.entity_id AND l.rn = 1
			WHERE ue.user_id = ? AND ue.entity_lot = 'metadata'),
		theirs AS (SELECT entity_id, user_id, rating, row_number() OVER (PARTITION BY user_id, entity_id ORDER BY posted_on DESC) rn
			FROM review WHERE user_id <> ? AND entity_lot = 'metadata' AND rating IS NOT NULL AND visibility = 'public'),
		votes AS (SELECT t.to_metadata_id id, mine.w, mine.id work, '' person, t.rowid pos FROM mine
				JOIN metadata_to_metadata t ON t.from_metadata_id = mine.id AND t.relation = 'suggestion'
			UNION ALL SELECT entity_id, (rating - 50) / 50.0 * 1.5, '', user_id, 0 FROM theirs WHERE rn = 1)
		SELECT id, score, work, person FROM (SELECT *, row_number() OVER (PARTITION BY work, person ORDER BY score DESC, pos) nth FROM (
		SELECT v.id, sum(v.w) score, max(v.w), v.work, v.person, v.pos FROM votes v JOIN metadata m ON m.id = v.id
		WHERE v.id NOT IN (SELECT id FROM mine)
		AND (m.lot, m.title) NOT IN (SELECT x.lot, x.title FROM metadata x JOIN mine ON mine.id = x.id)`+where+`
		GROUP BY v.id HAVING score > 0)) ORDER BY score / (0.9 + 0.1 * nth) DESC, id LIMIT ? OFFSET ?`, append(args, f.Limit+1, f.Offset)...)
	if err != nil {
		return nil, false, err
	}
	var ids, works, people []string
	for rows.Next() {
		var x SuggestedWork
		var id, work, person string
		if err := rows.Scan(&id, &x.Score, &work, &person); err != nil {
			rows.Close()
			return nil, false, err
		}
		out, ids, works, people = append(out, x), append(ids, id), append(works, work), append(people, person)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, false, err
	}
	if len(out) > f.Limit {
		more = true
		out, ids, works = out[:f.Limit], ids[:f.Limit], works[:f.Limit]
	}
	byID := map[string]*Metadata{}
	ms, err := s.MetadataMany(ctx, append(ids, works...))
	if err != nil {
		return nil, false, err
	}
	for _, m := range ms {
		if m != nil {
			byID[m.ID] = m
		}
	}
	found := make([]*Metadata, 0, len(ids))
	for i := range out {
		out[i].Metadata, out[i].Because = byID[ids[i]], byID[works[i]]
		found = append(found, out[i].Metadata)
	}
	if err := s.AddOthers(ctx, userID, found); err != nil {
		return nil, false, err
	}
	for i := range out {
		if out[i].Metadata == nil {
			continue
		}
		for _, o := range out[i].Metadata.Others {
			if o.UserID == people[i] {
				out[i].Person = &o
			}
		}
	}
	return out, more, nil
}
