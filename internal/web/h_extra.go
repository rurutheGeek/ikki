package web

import (
	"net/http"
	"time"

	"github.com/rurutheGeek/ikki/internal/store"
)

func (s *Server) calendarPage(w http.ResponseWriter, r *http.Request, u *store.User) {
	month, err := time.Parse("2006-01", r.URL.Query().Get("month"))
	if err != nil {
		now := time.Now()
		month = time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, time.Local)
	}
	start := month.AddDate(0, 0, -int(month.Weekday()))
	end := start.AddDate(0, 0, 42)
	events, err := s.Store.Calendar(r.Context(), u.ID, start.Format("2006-01-02"), end.Format("2006-01-02"))
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	byDay := map[string][]store.CalendarEntry{}
	for _, e := range events {
		byDay[e.Date] = append(byDay[e.Date], e)
	}
	type day struct {
		Date   string
		Num    int
		In     bool
		Today  bool
		Events []store.CalendarEntry
	}
	today := time.Now().Format("2006-01-02")
	var days []day
	for d := start; d.Before(end); d = d.AddDate(0, 0, 1) {
		k := d.Format("2006-01-02")
		days = append(days, day{Date: k, Num: d.Day(), In: d.Month() == month.Month(), Today: k == today, Events: byDay[k]})
	}
	s.render(w, r, "calendar", map[string]any{"Month": month.Format("2006-01"), "Prev": month.AddDate(0, -1, 0).Format("2006-01"),
		"Next": month.AddDate(0, 1, 0).Format("2006-01"), "Days": days})
}

func (s *Server) statisticsPage(w http.ResponseWriter, r *http.Request, u *store.User) {
	q := r.URL.Query()
	st, err := s.Store.UserStats(r.Context(), u.ID, q.Get("from"), q.Get("to"))
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	maxBucket := 1
	for _, b := range st.RatingBuckets {
		if b > maxBucket {
			maxBucket = b
		}
	}
	maxYear := 1
	for _, y := range st.ByYear {
		if y.Count > maxYear {
			maxYear = y.Count
		}
	}
	s.render(w, r, "statistics", map[string]any{"S": st, "From": q.Get("from"), "To": q.Get("to"), "MaxBucket": maxBucket, "MaxYear": maxYear})
}
