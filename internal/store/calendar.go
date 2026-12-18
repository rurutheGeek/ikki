package store

import (
	"context"
	"encoding/json"

	"github.com/rurutheGeek/ikki/internal/db"
	"github.com/rurutheGeek/ikki/internal/media"
)

type CalendarExtra struct {
	Season  int    `json:"season,omitempty"`
	Episode int    `json:"episode,omitempty"`
	Title   string `json:"title,omitempty"`
}

// ReplaceCalendar rebuilds the release dates of a work from its details.
func (s *Store) ReplaceCalendar(ctx context.Context, metadataID string, d media.Details) error {
	type ev struct {
		date  string
		extra CalendarExtra
	}
	var evs []ev
	if len(d.PublishDate) >= 10 {
		evs = append(evs, ev{date: d.PublishDate[:10]})
	}
	for _, a := range d.Specifics.AiringSchedule {
		if len(a.AiringAt) >= 10 {
			evs = append(evs, ev{date: a.AiringAt[:10], extra: CalendarExtra{Episode: a.Episode}})
		}
	}
	for _, se := range d.Specifics.Seasons {
		for _, ep := range se.Episodes {
			if len(ep.PublishDate) >= 10 {
				evs = append(evs, ev{date: ep.PublishDate[:10], extra: CalendarExtra{Season: se.Number, Episode: ep.Number, Title: ep.Name}})
			}
		}
	}
	for _, ep := range d.Specifics.PodcastEpisodes {
		if len(ep.PublishDate) >= 10 {
			evs = append(evs, ev{date: ep.PublishDate[:10], extra: CalendarExtra{Episode: ep.Number, Title: ep.Title}})
		}
	}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, `DELETE FROM calendar_event WHERE metadata_id = ?`, metadataID); err != nil {
		return err
	}
	for _, e := range evs {
		b, _ := json.Marshal(e.extra)
		if _, err := tx.ExecContext(ctx, `INSERT OR IGNORE INTO calendar_event(id, metadata_id, date, extra) VALUES (?,?,?,?)`,
			db.NewID("cal"), metadataID, e.date, string(b)); err != nil {
			return err
		}
	}
	return tx.Commit()
}

type CalendarEntry struct {
	Metadata *Metadata
	Date     string
	Extra    CalendarExtra
}

// Calendar returns events between from and to (YYYY-MM-DD) for works the user tracks.
func (s *Store) Calendar(ctx context.Context, userID, from, to string) ([]CalendarEntry, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT metadata_id, date, extra FROM calendar_event
		WHERE date >= ? AND date <= ? AND metadata_id IN (SELECT entity_id FROM user_to_entity WHERE user_id = ? AND entity_lot = 'metadata')
		ORDER BY date`, from, to, userID)
	if err != nil {
		return nil, err
	}
	var out []CalendarEntry
	var ids []string
	for rows.Next() {
		var e CalendarEntry
		var id, extra string
		rows.Scan(&id, &e.Date, &extra)
		json.Unmarshal([]byte(extra), &e.Extra)
		ids = append(ids, id)
		out = append(out, e)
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

func uniq(in []string) []string {
	seen := map[string]bool{}
	var out []string
	for _, s := range in {
		if !seen[s] {
			seen[s] = true
			out = append(out, s)
		}
	}
	return out
}
