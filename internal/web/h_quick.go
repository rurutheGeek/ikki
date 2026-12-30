package web

import (
	"bytes"
	"context"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"sync"

	"github.com/rurutheGeek/ikki/internal/db"
	"github.com/rurutheGeek/ikki/internal/i18n"
	"github.com/rurutheGeek/ikki/internal/media"
	"github.com/rurutheGeek/ikki/internal/store"
)

// The quick menu records a rating, a state or a list from a card, without
// leaving the page. Each action can be taken back once.

type undoStep struct {
	token, metadataID string
	run               func(context.Context) error
}

// undoLog keeps the last action of each user. Losing it on restart is fine.
type undoLog struct {
	mu   sync.Mutex
	last map[string]undoStep
}

func (l *undoLog) put(userID, metadataID string, run func(context.Context) error) string {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.last == nil {
		l.last = map[string]undoStep{}
	}
	token := db.NewID("und")
	l.last[userID] = undoStep{token, metadataID, run}
	return token
}

func (l *undoLog) take(userID, metadataID, token string) func(context.Context) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	x, ok := l.last[userID]
	if !ok || x.token != token || x.metadataID != metadataID {
		return nil
	}
	delete(l.last, userID)
	return x.run
}

type quickChoice struct {
	Value, Label string
	On, Current  bool
}

type quickList struct {
	ID, Name, System string
	On               bool
}

// quickRatings are the buttons for a scale; none for percentages, which are typed.
func quickRatings(scale store.ReviewScale, current string) []quickChoice {
	n, stars := 5, true
	switch scale {
	case store.OutOfHundred:
		return nil
	case store.OutOfTen:
		n, stars = 10, false
	case store.ThreePointSmiley:
		n, stars = 3, false
	}
	cur, _ := strconv.ParseFloat(current, 64)
	out := make([]quickChoice, 0, n)
	for i := 1; i <= n; i++ {
		c := quickChoice{Value: strconv.Itoa(i), Label: strconv.Itoa(i), Current: current != "" && cur == float64(i)}
		c.On = c.Current
		if stars {
			c.On = float64(i) <= cur
			c.Label = ""
		}
		if scale == store.ThreePointSmiley {
			c.Label = []string{"😞", "😐", "😀"}[i-1]
		}
		out = append(out, c)
	}
	return out
}

// quickLists are the lists the menu offers: not the ones that repeat the state.
func (s *Server) quickLists(ctx context.Context, u *store.User, m *store.Metadata) ([]quickList, error) {
	cols, err := s.Store.Collections(ctx, u.ID)
	if err != nil {
		return nil, err
	}
	var out []quickList
	for _, c := range cols {
		if c.System != "" && c.System != "owned" && c.System != "watchlist" || !listFits(m.Lot, c.System) || !c.CanEdit(u.ID) {
			continue
		}
		_, on := s.Store.ListEntry(ctx, c.ID, m.ID)
		out = append(out, quickList{ID: c.ID, Name: c.Name, System: c.System, On: on})
	}
	return out, nil
}

// writeQuick sends the menu for a work and the marks its cards should now show.
// The page of a work asks for itself instead, to show everything that changed.
func (s *Server) writeQuick(w http.ResponseWriter, r *http.Request, u *store.User, m *store.Metadata, message, undo string) {
	ctx := r.Context()
	if r.FormValue("view") == "item" {
		w.Header().Set("X-Ikki-Message", url.PathEscape(message))
		w.Header().Set("X-Ikki-Undo", undo)
		w.Header().Set("Cache-Control", "no-store")
		s.itemPage(w, r, u)
		return
	}
	marks, err := s.Store.CardMarks(ctx, u.ID, m.ID)
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	lists, err := s.quickLists(ctx, u, m)
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	if m.ID != "" {
		if err := s.Store.AddOthers(ctx, u.ID, []*store.Metadata{m}); err != nil {
			s.serverError(w, r, err)
			return
		}
	}
	marks.Metadata = m
	lang, scale := s.lang(r), u.Preferences.ReviewScale
	current := ratingInputValue(scale, marks.Rating)
	data := map[string]any{"M": m, "Lang": lang, "Scale": scale, "State": marks.State, "Rating": marks.Rating,
		"Choices": quickRatings(scale, current), "Current": current, "Lists": lists, "Message": message, "Undo": undo,
		"Tags": marks.Lists, "Progress": marks.Progress, "Memo": marks.Memo, "Item": marks}
	if m.ID != "" { // a search result that is not stored has no ID to give a plugin
		data["Actions"] = pluginActions(s.pluginsOf(u), lang)
	}
	s.loadTemplates()
	var buf bytes.Buffer
	if err := s.tmpl.ExecuteTemplate(&buf, "quick_menu", data); err != nil {
		s.serverError(w, r, err)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	buf.WriteTo(w)
}

func (s *Server) quickMenu(w http.ResponseWriter, r *http.Request, u *store.User) {
	m, err := s.Store.Metadata(r.Context(), r.PathValue("id"))
	if err != nil {
		http.NotFound(w, r)
		return
	}
	s.writeQuick(w, r, u, m, "", "")
}

// newResultMenu is the menu of a search result. Opening it stores nothing.
func (s *Server) newResultMenu(w http.ResponseWriter, r *http.Request, u *store.User) {
	it, ok := s.searchResult(w, r)
	if !ok {
		return
	}
	m, err := s.Store.MetadataBySource(r.Context(), it.Source, it.Lot, it.Identifier)
	if err != nil { // not stored: a work without an ID has no records
		m = &store.Metadata{Lot: it.Lot, Source: it.Source, Identifier: it.Identifier, Title: it.Title}
	}
	s.writeQuick(w, r, u, m, "", "")
}

// newResultSave is the first thing chosen on a search result: the work is
// stored, with its details (finishing needs to know how long it is), and the
// choice recorded.
func (s *Server) newResultSave(w http.ResponseWriter, r *http.Request, u *store.User) {
	it, ok := s.searchResult(w, r)
	if !ok {
		return
	}
	switch r.FormValue("do") {
	case "rate", "state", "list", "memo":
	default: // nothing to undo on a work that was not stored
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	id, err := s.Store.EnsurePartial(r.Context(), it)
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	m, err := s.Store.Metadata(r.Context(), id)
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	s.applyQuick(w, r, u, s.withDetails(r.Context(), m))
}

// withDetails fetches what a work lacks before something is recorded on it:
// finishing needs to know how long it is. Without an answer it goes on.
func (s *Server) withDetails(ctx context.Context, m *store.Metadata) *store.Metadata {
	if !m.IsPartial {
		return m
	}
	full, err := s.ensureDetails(ctx, m, false)
	if err != nil {
		s.Log.Warn("details not fetched", "id", m.ID, "err", err) // tried again in the background
		return m
	}
	return full
}

func (s *Server) quickSave(w http.ResponseWriter, r *http.Request, u *store.User) {
	m, err := s.Store.Metadata(r.Context(), r.PathValue("id"))
	if err != nil {
		http.NotFound(w, r)
		return
	}
	s.applyQuick(w, r, u, s.withDetails(r.Context(), m))
}

// applyQuick records what was chosen in the menu of a stored work.
func (s *Server) applyQuick(w http.ResponseWriter, r *http.Request, u *store.User, m *store.Metadata) {
	ctx := r.Context()
	var err error
	lang, value := s.lang(r), r.FormValue("value")
	if r.FormValue("do") == "undo" {
		run := s.undos.take(u.ID, m.ID, r.FormValue("token"))
		if run == nil {
			http.Error(w, "nothing to undo", http.StatusConflict)
			return
		}
		if err := run(ctx); err != nil {
			s.serverError(w, r, err)
			return
		}
		s.writeQuick(w, r, u, m, i18n.T(lang, "quick.undone"), "")
		return
	}
	inLibrary := s.Store.InLibrary(ctx, u.ID, m.ID)
	var undo func(context.Context) error
	switch r.FormValue("do") {
	case "rate":
		undo, err = s.quickRate(ctx, u, m, value)
	case "state":
		undo, err = s.quickState(ctx, u, m, media.SeenState(value))
	case "next":
		undo, err = s.quickNext(ctx, u, m, value)
	case "progress":
		undo, err = s.quickProgress(ctx, u, m, r)
	case "list":
		undo, err = s.quickListToggle(ctx, u, m, value)
	case "memo":
		undo, err = s.quickMemo(ctx, u, m, value)
	default:
		err = errEmpty
	}
	if err != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		s.Log.Warn("quick save", "item", m.ID, "err", err)
		return
	}
	if undo == nil { // nothing changed
		s.writeQuick(w, r, u, m, "", "")
		return
	}
	token := s.undos.put(u.ID, m.ID, func(ctx context.Context) error {
		if err := undo(ctx); err != nil {
			return err
		}
		if !inLibrary {
			return s.Store.Untrack(ctx, u.ID, m.ID)
		}
		return nil
	})
	s.writeQuick(w, r, u, m, i18n.T(lang, "flash.saved"), token)
}

// quickRate sets the rating and leaves the rest of the review alone. Choosing
// the rating already set takes it off.
func (s *Server) quickRate(ctx context.Context, u *store.User, m *store.Metadata, value string) (func(context.Context) error, error) {
	old, err := s.Store.RatedReview(ctx, u.ID, m.ID)
	if err != nil {
		return nil, err
	}
	rating := RatingFromInput(u.Preferences.ReviewScale, value)
	if old != nil && old.Rating != nil && value == ratingInputValue(u.Preferences.ReviewScale, old.Rating) {
		rating = nil
	} else if rating == nil {
		return nil, errEmpty
	}
	if old == nil {
		id, err := s.saveReview(ctx, u, store.Review{EntityID: m.ID, Rating: rating})
		if err != nil {
			return nil, err
		}
		return func(ctx context.Context) error { return s.Store.DeleteReview(ctx, u.ID, id) }, nil
	}
	next := *old
	next.Rating = rating
	// a review with nothing left in it goes, unless people replied to it
	if rating == nil && next.Text == "" {
		comments, err := s.Store.ReviewComments(ctx, u.ID, old.ID)
		if err != nil {
			return nil, err
		}
		if len(comments) == 0 {
			if err := s.Store.DeleteReview(ctx, u.ID, old.ID); err != nil {
				return nil, err
			}
			again := *old
			again.ID = ""
			return func(ctx context.Context) error { _, err := s.Store.SaveReview(ctx, again); return err }, nil
		}
	}
	if _, err := s.Store.SaveReview(ctx, next); err != nil {
		return nil, err
	}
	return func(ctx context.Context) error { _, err := s.Store.SaveReview(ctx, *old); return err }, nil
}

// quickState moves the latest history entry to a state. Starting a work that
// was finished or dropped begins a new entry.
func (s *Server) quickState(ctx context.Context, u *store.User, m *store.Metadata, state media.SeenState) (func(context.Context) error, error) {
	if !slices.Contains(m.Lot.States(), state) {
		return nil, errEmpty
	}
	old := s.Store.LatestSeen(ctx, u.ID, m.ID)
	if old != nil && old.State == state {
		return nil, nil
	}
	over := old != nil && (old.State == media.Completed || old.State == media.Dropped)
	if old == nil || over && state == media.InProgress {
		return s.quickSeen(ctx, u, m, nil, store.Seen{State: state}, false)
	}
	next := *old
	next.State = state
	return s.quickSeen(ctx, u, m, old, next, false)
}

// quickNext moves on by one episode, chapter or volume; at the end the work is
// completed. value names the counter when the work has more than one.
func (s *Server) quickNext(ctx context.Context, u *store.User, m *store.Metadata, value string) (func(context.Context) error, error) {
	old := s.Store.LatestSeen(ctx, u.ID, m.ID)
	var next store.Seen
	if old != nil {
		if old.State == media.Completed {
			return nil, errEmpty // there is nothing after the end
		}
		next = *old
	}
	if value == "" {
		value = store.Counter(m.Lot, next.Extra)
	}
	at, ok := store.Next(m, next.Extra, value)
	if !ok {
		return nil, errEmpty
	}
	next.Extra, next.State = at, media.InProgress
	return s.quickSeen(ctx, u, m, old, next, false)
}

// quickProgress sets where the user is, as typed. What the form does not send
// is left alone.
func (s *Server) quickProgress(ctx context.Context, u *store.User, m *store.Metadata, r *http.Request) (func(context.Context) error, error) {
	old := s.Store.LatestSeen(ctx, u.ID, m.ID)
	was := store.Seen{}
	if old != nil {
		was = *old
	}
	next := seenFromForm(r, m.Lot, was.Extra)
	next.State = media.InProgress
	if old != nil {
		next.State, next.StartedOn, next.FinishedOn = old.State, old.StartedOn, old.FinishedOn
	}
	keepUnsent(&next, &was, r.PostForm)
	given := r.PostForm.Has("progress")
	if !given {
		next.Progress = was.Progress
	}
	if next.Extra.Equal(was.Extra) && next.ManualMinutes == was.ManualMinutes && next.Progress == was.Progress {
		return nil, nil
	}
	return s.quickSeen(ctx, u, m, old, next, given)
}

// quickSeen stores next in place of old, or as a new entry when old is nil.
func (s *Server) quickSeen(ctx context.Context, u *store.User, m *store.Metadata, old *store.Seen, next store.Seen, progressGiven bool) (func(context.Context) error, error) {
	watchlist, err := s.Store.SystemCollection(ctx, u.ID, "watchlist")
	if err != nil {
		return nil, err
	}
	noted, wanted := s.Store.ListEntry(ctx, watchlist, m.ID)
	if next.State == media.InProgress && store.AtEnd(m, next.Extra) && (old == nil || !old.Extra.Equal(next.Extra)) {
		next.State = media.Completed
	}
	var back func(context.Context) error
	if old == nil {
		id, err := s.addSeen(ctx, u, m, next, next.State, true)
		if err != nil {
			return nil, err
		}
		back = func(ctx context.Context) error { return s.Store.DeleteSeen(ctx, u.ID, id) }
	} else {
		if err := s.updateSeen(ctx, u, old, next, progressGiven); err != nil {
			return nil, err
		}
		back = func(ctx context.Context) error { return s.Store.UpdateSeen(ctx, *old) }
	}
	return func(ctx context.Context) error {
		if err := back(ctx); err != nil {
			return err
		}
		if wanted { // recording history took it off the watchlist
			return s.Store.AddToCollection(ctx, u.ID, watchlist, "metadata", m.ID, noted)
		}
		return nil
	}, nil
}

func (s *Server) quickMemo(ctx context.Context, u *store.User, m *store.Metadata, text string) (func(context.Context) error, error) {
	old := s.Store.Memo(ctx, u.ID, m.ID)
	if err := s.saveMemo(ctx, u, m.ID, text); err != nil {
		return nil, err
	}
	if s.Store.Memo(ctx, u.ID, m.ID) == old {
		return nil, nil
	}
	return func(ctx context.Context) error { return s.Store.SaveMemo(ctx, u.ID, m.ID, old) }, nil
}

func (s *Server) quickListToggle(ctx context.Context, u *store.User, m *store.Metadata, id string) (func(context.Context) error, error) {
	c, err := s.Store.Collection(ctx, id)
	if err != nil {
		return nil, err
	}
	if !c.CanEdit(u.ID) {
		return nil, errBadLot
	}
	if noted, on := s.Store.ListEntry(ctx, c.ID, m.ID); on {
		if err := s.Store.RemoveFromCollection(ctx, c.ID, "metadata", m.ID); err != nil {
			return nil, err
		}
		return func(ctx context.Context) error {
			return s.Store.AddToCollection(ctx, u.ID, c.ID, "metadata", m.ID, noted)
		}, nil
	}
	if err := s.addToCollection(ctx, u, c, "metadata", m.ID, nil); err != nil {
		return nil, err
	}
	return func(ctx context.Context) error { return s.Store.RemoveFromCollection(ctx, c.ID, "metadata", m.ID) }, nil
}
