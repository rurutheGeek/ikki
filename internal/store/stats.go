package store

import (
	"context"
	"encoding/json"

	"github.com/rurutheGeek/ikki/internal/media"
)

type LotStats struct {
	Lot       media.Lot
	Count     int
	Completed int
	Minutes   int
	Episodes  int
	Chapters  float64
	Pages     int
}

type Stats struct {
	Lots          []LotStats
	TotalMinutes  int
	Reviews       int
	RatingBuckets [5]int // 1..5 stars
	ByYear        []YearCount
	TopGenres     []Genre
}

type YearCount struct {
	Year  string
	Count int
}

// UserStats computes statistics from a user's history. from/to are YYYY-MM-DD or "".
func (s *Store) UserStats(ctx context.Context, userID, from, to string) (*Stats, error) {
	st := &Stats{}
	if to == "" {
		to = "9999"
	}
	rows, err := s.DB.QueryContext(ctx, `SELECT m.id, m.lot, m.specifics, x.state, x.progress, coalesce(x.manual_time_spent_minutes,0)
		FROM seen x JOIN metadata m ON m.id = x.metadata_id
		WHERE x.user_id = ? AND coalesce(x.finished_on, x.started_on, x.created_on) >= ? AND coalesce(x.finished_on, x.started_on, x.created_on) <= ?`, userID, from, to)
	if err != nil {
		return nil, err
	}
	byLot := map[media.Lot]*LotStats{}
	seenWork := map[string]bool{}
	for rows.Next() {
		var lot media.Lot
		var id, spec, state string
		var progress float64
		var manual int
		rows.Scan(&id, &lot, &spec, &state, &progress, &manual)
		ls := byLot[lot]
		if ls == nil {
			ls = &LotStats{Lot: lot}
			byLot[lot] = ls
		}
		if !seenWork[id] {
			seenWork[id] = true
			ls.Count++
		}
		var sp media.Specifics
		json.Unmarshal([]byte(spec), &sp)
		done := state == string(media.Completed)
		if done {
			ls.Completed++
		}
		if done || progress > 0 {
			mins := manual
			if mins == 0 {
				switch lot {
				case media.VideoGame:
					if sp.TimeToBeat != nil {
						mins = sp.TimeToBeat.Normally
					}
				case media.VisualNovel:
					mins = sp.Length
				case media.Show:
					for _, se := range sp.Seasons {
						for _, ep := range se.Episodes {
							mins += ep.Runtime
						}
					}
				default:
					mins = sp.Runtime
				}
			}
			if !done && manual == 0 {
				mins = int(float64(mins) * progress / 100)
			}
			ls.Minutes += mins
		}
		if done {
			ls.Episodes += sp.Episodes
			ls.Chapters += sp.Chapters
			ls.Pages += sp.Pages
		}
	}
	rows.Close()
	for _, l := range media.AllLots() {
		if ls := byLot[l]; ls != nil {
			st.Lots = append(st.Lots, *ls)
			st.TotalMinutes += ls.Minutes
		}
	}
	rrows, err := s.DB.QueryContext(ctx, `SELECT rating FROM review WHERE user_id = ? AND rating IS NOT NULL AND posted_on >= ? AND posted_on <= ?`, userID, from, to)
	if err != nil {
		return nil, err
	}
	for rrows.Next() {
		var r float64
		rrows.Scan(&r)
		st.Reviews++
		b := int((r + 19.999) / 20)
		if b < 1 {
			b = 1
		}
		if b > 5 {
			b = 5
		}
		st.RatingBuckets[b-1]++
	}
	rrows.Close()
	yrows, err := s.DB.QueryContext(ctx, `SELECT substr(finished_on,1,4) y, count(*) FROM seen WHERE user_id = ? AND state = 'completed' AND finished_on IS NOT NULL
		GROUP BY y ORDER BY y DESC LIMIT 15`, userID)
	if err != nil {
		return nil, err
	}
	for yrows.Next() {
		var y YearCount
		yrows.Scan(&y.Year, &y.Count)
		st.ByYear = append(st.ByYear, y)
	}
	yrows.Close()
	grows, err := s.DB.QueryContext(ctx, `SELECT g.id, g.name, count(*) n FROM user_to_entity ue JOIN metadata_to_genre mg ON mg.metadata_id = ue.entity_id
		JOIN genre g ON g.id = mg.genre_id WHERE ue.user_id = ? AND ue.entity_lot = 'metadata' GROUP BY g.id ORDER BY n DESC LIMIT 15`, userID)
	if err != nil {
		return nil, err
	}
	for grows.Next() {
		var g Genre
		grows.Scan(&g.ID, &g.Name, &g.Count)
		st.TopGenres = append(st.TopGenres, g)
	}
	grows.Close()
	return st, nil
}
