package integrations

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/rurutheGeek/ikki/internal/db"
	"github.com/rurutheGeek/ikki/internal/media"
	"github.com/rurutheGeek/ikki/internal/store"
)

const maxFailures = 5

type Service struct {
	Store *store.Store
	Log   *slog.Logger
	// EnsureDetails loads full details for a stored work (to know episode counts).
	EnsureDetails func(ctx context.Context, metadataID string)

	Sinks  map[string]Sink
	Yanks  map[string]Yank
	Pushes map[string]Push

	mu          sync.Mutex
	yankRunning bool
}

func (s *Service) Register(items ...any) {
	if s.Sinks == nil {
		s.Sinks, s.Yanks, s.Pushes = map[string]Sink{}, map[string]Yank{}, map[string]Push{}
	}
	for _, it := range items {
		switch x := it.(type) {
		case Sink:
			s.Sinks[x.Provider()] = x
		case Yank:
			s.Yanks[x.Provider()] = x
		case Push:
			s.Pushes[x.Provider()] = x
		}
	}
}

// Kind returns sink, yank or push for a provider name.
func (s *Service) Kind(provider string) string {
	if _, ok := s.Sinks[provider]; ok {
		return "sink"
	}
	if _, ok := s.Yanks[provider]; ok {
		return "yank"
	}
	if _, ok := s.Pushes[provider]; ok {
		return "push"
	}
	return ""
}

func (s *Service) FieldsFor(provider string) []Field {
	switch s.Kind(provider) {
	case "sink":
		return s.Sinks[provider].Fields()
	case "yank":
		return s.Yanks[provider].Fields()
	case "push":
		return s.Pushes[provider].Fields()
	}
	return nil
}

func (s *Service) Providers() []string {
	var out []string
	for k := range s.Sinks {
		out = append(out, k)
	}
	for k := range s.Yanks {
		out = append(out, k)
	}
	for k := range s.Pushes {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

type Integration struct {
	ID              string
	UserID          string
	Lot             string
	Provider        string
	Name            string
	Settings        map[string]string
	IsDisabled      bool
	MinProgress     float64
	MaxProgress     float64
	LastTriggeredOn string
	CreatedOn       string
	Logs            []Log
}

type Log struct {
	OK        bool
	Message   string
	CreatedOn string
}

const cols = `id, user_id, lot, provider, coalesce(name,''), settings, is_disabled, minimum_progress, maximum_progress, coalesce(last_triggered_on,''), created_on`

func scan(sc interface{ Scan(...any) error }) (*Integration, error) {
	var it Integration
	var settings string
	if err := sc.Scan(&it.ID, &it.UserID, &it.Lot, &it.Provider, &it.Name, &settings, &it.IsDisabled, &it.MinProgress, &it.MaxProgress, &it.LastTriggeredOn, &it.CreatedOn); err != nil {
		return nil, err
	}
	json.Unmarshal([]byte(settings), &it.Settings)
	return &it, nil
}

func (s *Service) List(ctx context.Context, userID string) ([]*Integration, error) {
	rows, err := s.Store.DB.QueryContext(ctx, `SELECT `+cols+` FROM integration WHERE user_id = ? ORDER BY created_on`, userID)
	if err != nil {
		return nil, err
	}
	var out []*Integration
	for rows.Next() {
		it, err := scan(rows)
		if err != nil {
			rows.Close()
			return nil, err
		}
		out = append(out, it)
	}
	rows.Close()
	for _, it := range out {
		it.Logs, _ = s.logs(ctx, it.ID)
	}
	return out, nil
}

func (s *Service) get(ctx context.Context, id string) (*Integration, error) {
	return scan(s.Store.DB.QueryRowContext(ctx, `SELECT `+cols+` FROM integration WHERE id = ?`, id))
}

func (s *Service) logs(ctx context.Context, id string) ([]Log, error) {
	rows, err := s.Store.DB.QueryContext(ctx, `SELECT ok, coalesce(message,''), created_on FROM integration_log WHERE integration_id = ? ORDER BY created_on DESC LIMIT 10`, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Log
	for rows.Next() {
		var l Log
		rows.Scan(&l.OK, &l.Message, &l.CreatedOn)
		out = append(out, l)
	}
	return out, rows.Err()
}

func (s *Service) Create(ctx context.Context, userID, provider, name string, settings map[string]string, minP, maxP float64) (string, error) {
	kind := s.Kind(provider)
	if kind == "" {
		return "", fmt.Errorf("unknown integration %q", provider)
	}
	for _, f := range s.FieldsFor(provider) {
		if f.Required && strings.TrimSpace(settings[f.Name]) == "" {
			return "", fmt.Errorf("missing %s", f.Name)
		}
	}
	if minP <= 0 {
		minP = 2
	}
	if maxP <= 0 || maxP > 100 {
		maxP = 95
	}
	b, _ := json.Marshal(settings)
	id := db.NewID("int")
	_, err := s.Store.DB.ExecContext(ctx, `INSERT INTO integration(id, user_id, lot, provider, name, settings, minimum_progress, maximum_progress) VALUES (?,?,?,?,?,?,?,?)`,
		id, userID, kind, provider, name, string(b), minP, maxP)
	if err == nil && kind == "yank" {
		s.EnsureYank()
	}
	return id, err
}

func (s *Service) Delete(ctx context.Context, userID, id string) error {
	_, err := s.Store.DB.ExecContext(ctx, `DELETE FROM integration WHERE id = ? AND user_id = ?`, id, userID)
	return err
}

func (s *Service) SetDisabled(ctx context.Context, userID, id string, disabled bool) error {
	_, err := s.Store.DB.ExecContext(ctx, `UPDATE integration SET is_disabled = ? WHERE id = ? AND user_id = ?`, disabled, id, userID)
	if err == nil && !disabled {
		s.EnsureYank()
	}
	return err
}

func (s *Service) record(ctx context.Context, it *Integration, err error, msg string) {
	ok := err == nil
	if err != nil {
		msg = err.Error()
	}
	s.Store.DB.ExecContext(ctx, `INSERT INTO integration_log(id, integration_id, ok, message) VALUES (?,?,?,?)`, db.NewID("ilg"), it.ID, ok, msg)
	s.Store.DB.ExecContext(ctx, `UPDATE integration SET last_triggered_on = ? WHERE id = ?`, db.Now(), it.ID)
	s.Store.DB.ExecContext(ctx, `DELETE FROM integration_log WHERE integration_id = ? AND id NOT IN (SELECT id FROM integration_log WHERE integration_id = ? ORDER BY created_on DESC LIMIT 50)`, it.ID, it.ID)
	if !ok {
		var fails int
		s.Store.DB.QueryRowContext(ctx, `SELECT count(*) FROM (SELECT ok FROM integration_log WHERE integration_id = ? ORDER BY created_on DESC LIMIT ?) WHERE ok = 0`, it.ID, maxFailures).Scan(&fails)
		if fails >= maxFailures && it.Settings["never_pause"] != "on" {
			s.Store.DB.ExecContext(ctx, `UPDATE integration SET is_disabled = 1 WHERE id = ?`, it.ID)
		}
	}
}

// HandleWebhook serves POST /hooks/{id}.
func (s *Service) HandleWebhook(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	it, err := s.get(ctx, r.PathValue("id"))
	if err != nil || it.Lot != "sink" {
		http.NotFound(w, r)
		return
	}
	if it.IsDisabled {
		http.Error(w, "integration disabled", http.StatusConflict)
		return
	}
	sink := s.Sinks[it.Provider]
	if sink == nil {
		http.NotFound(w, r)
		return
	}
	body, err := io.ReadAll(io.LimitReader(r.Body, 8<<20))
	if err != nil {
		http.Error(w, "bad body", http.StatusBadRequest)
		return
	}
	items, err := sink.Parse(it.Settings, r, body)
	if err != nil {
		s.record(ctx, it, err, "")
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	if len(items) == 0 {
		w.Write([]byte("ignored"))
		return
	}
	n, err := s.Apply(ctx, it, items)
	s.record(ctx, it, err, fmt.Sprintf("%d updated", n))
	if err != nil {
		http.Error(w, err.Error(), http.StatusUnprocessableEntity)
		return
	}
	w.Write([]byte("ok"))
}

// Apply records progress items for the integration's user.
func (s *Service) Apply(ctx context.Context, it *Integration, items []Progress) (int, error) {
	n := 0
	var errs []string
	for _, p := range items {
		if err := s.applyOne(ctx, it, p); err != nil {
			errs = append(errs, fmt.Sprintf("%s: %v", firstNonEmpty(p.Title, p.Identifier), err))
			continue
		}
		n++
	}
	if len(errs) > 0 && n == 0 {
		return 0, errors.New(strings.Join(errs, "; "))
	}
	return n, nil
}

func firstNonEmpty(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

func (s *Service) applyOne(ctx context.Context, it *Integration, p Progress) error {
	if _, ok := media.ParseLot(string(p.Lot)); !ok || p.Identifier == "" {
		return fmt.Errorf("no usable id")
	}
	mid, err := s.Store.EnsurePartial(ctx, media.SearchItem{Lot: p.Lot, Source: p.Source, Identifier: p.Identifier, Title: firstNonEmpty(p.Title, p.Identifier)})
	if err != nil {
		return err
	}
	if s.EnsureDetails != nil {
		s.EnsureDetails(ctx, mid)
	}
	if p.OwnedOnly {
		owned, err := s.Store.SystemCollection(ctx, it.UserID, "owned")
		if err != nil {
			return err
		}
		return s.Store.AddToCollection(ctx, it.UserID, owned, "metadata", mid, nil)
	}
	if p.Progress < it.MinProgress {
		return nil
	}
	extra := store.SeenExtra{Season: p.Season, Episode: p.Episode, Chapter: p.Chapter, Volume: p.Volume, PodcastEpisode: p.PodcastEpisode}
	state := media.InProgress
	if p.Progress >= it.MaxProgress {
		state = media.Completed
	}
	cur := s.Store.LatestSeen(ctx, it.UserID, mid)
	sameUnit := cur != nil && cur.Extra.Season == extra.Season && cur.Extra.Episode == extra.Episode && cur.Extra.Chapter == extra.Chapter
	today := time.Now().Format("2006-01-02")
	if cur != nil && cur.State == media.InProgress && sameUnit {
		cur.State, cur.Progress = state, p.Progress
		if state == media.Completed {
			cur.FinishedOn = today
		}
		return s.Store.UpdateSeen(ctx, *cur)
	}
	if cur != nil && cur.State == media.Completed && sameUnit && cur.FinishedOn == today {
		return nil // already recorded today
	}
	x := store.Seen{UserID: it.UserID, MetadataID: mid, State: state, Progress: p.Progress, Extra: extra, StartedOn: today, ProviderWatchedOn: p.WatchedOn}
	if state == media.Completed {
		x.FinishedOn = today
	}
	_, err = s.Store.AddSeen(ctx, x)
	return err
}

// EnsureYank starts the polling loop if any enabled yank integration exists.
func (s *Service) EnsureYank() {
	if !s.anyEnabled("yank") {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.yankRunning {
		return
	}
	s.yankRunning = true
	go s.yankLoop()
}

func (s *Service) anyEnabled(kind string) bool {
	var n int
	s.Store.DB.QueryRow(`SELECT count(*) FROM integration WHERE lot = ? AND is_disabled = 0`, kind).Scan(&n)
	return n > 0
}

func (s *Service) yankLoop() {
	defer func() {
		s.mu.Lock()
		s.yankRunning = false
		s.mu.Unlock()
	}()
	t := time.NewTimer(30 * time.Second)
	defer t.Stop()
	for range t.C {
		if !s.anyEnabled("yank") {
			return
		}
		s.yankOnce(context.Background())
		t.Reset(10 * time.Minute)
	}
}

func (s *Service) yankOnce(ctx context.Context) {
	rows, err := s.Store.DB.QueryContext(ctx, `SELECT `+cols+` FROM integration WHERE lot = 'yank' AND is_disabled = 0`)
	if err != nil {
		return
	}
	var its []*Integration
	for rows.Next() {
		if it, err := scan(rows); err == nil {
			its = append(its, it)
		}
	}
	rows.Close()
	for _, it := range its {
		y := s.Yanks[it.Provider]
		if y == nil {
			continue
		}
		ctx, cancel := context.WithTimeout(ctx, 5*time.Minute)
		items, err := y.Fetch(ctx, it.Settings)
		n := 0
		if err == nil {
			n, err = s.Apply(ctx, it, items)
		}
		cancel()
		s.record(context.Background(), it, err, fmt.Sprintf("%d updated", n))
	}
}

// RunNow runs a yank integration immediately (from the settings page).
func (s *Service) RunNow(ctx context.Context, userID, id string) error {
	it, err := s.get(ctx, id)
	if err != nil || it.UserID != userID {
		return sql.ErrNoRows
	}
	y := s.Yanks[it.Provider]
	if y == nil {
		return fmt.Errorf("not a yank integration")
	}
	items, err := y.Fetch(ctx, it.Settings)
	n := 0
	if err == nil {
		n, err = s.Apply(ctx, it, items)
	}
	s.record(ctx, it, err, fmt.Sprintf("%d updated", n))
	return err
}

// Event is called by the web layer: collection_add or completed.
func (s *Service) Event(ctx context.Context, userID string, ev PushEvent) {
	rows, err := s.Store.DB.QueryContext(ctx, `SELECT `+cols+` FROM integration WHERE user_id = ? AND lot = 'push' AND is_disabled = 0`, userID)
	if err != nil {
		return
	}
	var its []*Integration
	for rows.Next() {
		if it, err := scan(rows); err == nil {
			its = append(its, it)
		}
	}
	rows.Close()
	for _, it := range its {
		p := s.Pushes[it.Provider]
		if p == nil {
			continue
		}
		go func(it *Integration) {
			ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
			defer cancel()
			err := p.Push(ctx, it.Settings, ev)
			s.record(ctx, it, err, ev.Kind+" "+ev.Metadata.Title)
		}(it)
	}
}
