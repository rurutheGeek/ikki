package integrations

import (
	"cmp"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"maps"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/rurutheGeek/ikki/internal/db"
	"github.com/rurutheGeek/ikki/internal/media"
	"github.com/rurutheGeek/ikki/internal/store"
)

const maxFailures = 5

// ErrNoShowFinder is returned by FindShow when no source can answer now.
var ErrNoShowFinder = errors.New("no show finder")

type Service struct {
	Store *store.Store
	Log   *slog.Logger
	// EnsureDetails loads full details for a stored work (to know episode counts).
	EnsureDetails func(ctx context.Context, metadataID string)
	// FindShow finds the TMDb ID of the show an episode belongs to (nil
	// without a TMDb key).
	FindShow func(ctx context.Context, episodeIDs map[string]string, showTitle string) (string, error)

	// FindGames finds the IGDB identifiers of games by their numbers in a store
	// (nil without a key for IGDB). titles, by number, are those of games to look
	// up by name when IGDB does not know the number.
	FindGames func(ctx context.Context, shop string, numbers []string, titles map[string]string) (map[string][]string, error)

	mu           sync.Mutex
	own, added   kinds // ikki's integrations, and those of plugins
	off          map[string]bool
	yankRunning  bool
	first, every time.Duration // of the fetch loop in tests; 0 for firstYank and everyYank
	showCache    map[string]string

	sessions sync.Mutex // one fetch with a session at a time
}

// kinds holds integrations by their provider's name.
type kinds struct {
	sinks  map[string]Sink
	yanks  map[string]Yank
	pushes map[string]Push
}

func (k *kinds) add(items []any) {
	if k.sinks == nil {
		k.sinks, k.yanks, k.pushes = map[string]Sink{}, map[string]Yank{}, map[string]Push{}
	}
	for _, it := range items {
		switch x := it.(type) {
		case Sink:
			k.sinks[x.Provider()] = x
		case Yank:
			k.yanks[x.Provider()] = x
		case Push:
			k.pushes[x.Provider()] = x
		}
	}
}

func (k *kinds) kind(provider string) string {
	if _, ok := k.sinks[provider]; ok {
		return "sink"
	}
	if _, ok := k.yanks[provider]; ok {
		return "yank"
	}
	if _, ok := k.pushes[provider]; ok {
		return "push"
	}
	return ""
}

func (s *Service) Register(items ...any) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.own.add(items)
}

// SetAdded replaces the integrations of plugins.
func (s *Service) SetAdded(items ...any) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.added = kinds{}
	s.added.add(items)
}

// SetOff says which of ikki's own integrations are turned off. Those set up
// with them stay, and rest.
func (s *Service) SetOff(off map[string]bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.off = off
}

// IsOwn reports whether ikki itself has an integration of this name.
func (s *Service) IsOwn(provider string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.own.kind(provider) != ""
}

func pick[T any](s *Service, provider string, of func(*kinds) map[string]T) T {
	s.mu.Lock()
	defer s.mu.Unlock()
	if x, ok := of(&s.own)[provider]; ok && !s.off[provider] {
		return x
	}
	return of(&s.added)[provider]
}

func (s *Service) sink(p string) Sink {
	return pick(s, p, func(k *kinds) map[string]Sink { return k.sinks })
}

func (s *Service) yank(p string) Yank {
	return pick(s, p, func(k *kinds) map[string]Yank { return k.yanks })
}

func (s *Service) pushTo(p string) Push {
	return pick(s, p, func(k *kinds) map[string]Push { return k.pushes })
}

// Kind returns sink, yank or push for a provider name.
func (s *Service) Kind(provider string) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	if k := s.own.kind(provider); k != "" && !s.off[provider] {
		return k
	}
	return s.added.kind(provider)
}

func (s *Service) FieldsFor(provider string) []Field {
	switch s.Kind(provider) {
	case "sink":
		return s.sink(provider).Fields()
	case "yank":
		return s.yank(provider).Fields()
	case "push":
		return s.pushTo(provider).Fields()
	}
	return nil
}

func (s *Service) Providers() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []string
	for _, k := range []*kinds{&s.own, &s.added} {
		out = slices.AppendSeq(out, maps.Keys(k.sinks))
		out = slices.AppendSeq(out, maps.Keys(k.yanks))
		out = slices.AppendSeq(out, maps.Keys(k.pushes))
	}
	out = slices.DeleteFunc(out, func(p string) bool { return s.off[p] })
	slices.Sort(out)
	return slices.Compact(out)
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
	if y, ok := s.yank(provider).(WithLogin); ok {
		session, err := y.Login(ctx, settings)
		if err != nil {
			return "", err
		}
		settings = maps.Clone(settings)
		for _, f := range y.Fields() {
			if f.Type == "code" {
				delete(settings, f.Name)
			}
		}
		settings[sessionKey] = string(session)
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
	if r := []rune(msg); len(r) > 2000 {
		msg = string(r[:2000]) + "…"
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
// maxWebhookBody bounds a webhook request; a whole export sent to the generic
// JSON hook is the biggest.
const maxWebhookBody = 8 << 20

// importingSink takes a whole document instead of progress updates.
type importingSink interface {
	Import(ctx context.Context, st *store.Store, userID string, body []byte) (string, error)
}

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
	sink := s.sink(it.Provider)
	if sink == nil {
		http.NotFound(w, r)
		return
	}
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxWebhookBody))
	if err != nil {
		http.Error(w, "body too large or unreadable", http.StatusRequestEntityTooLarge)
		return
	}
	if im, ok := sink.(importingSink); ok {
		msg, err := im.Import(ctx, s.Store, it.UserID, body)
		s.record(ctx, it, err, msg)
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		w.Write([]byte("ok"))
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
	msg, err := s.Apply(ctx, it, items)
	s.record(ctx, it, err, msg)
	if err != nil {
		http.Error(w, err.Error(), http.StatusUnprocessableEntity)
		return
	}
	w.Write([]byte("ok"))
}

// Apply records progress items for the integration's user.
// errNoMatch marks items ikki could not tie to a work. They are reported but
// do not count as failures, so they never pause the integration.
var errNoMatch = errors.New("no matching work")

// Apply records progress items for the integration's user and returns a
// summary for the log.
func (s *Service) Apply(ctx context.Context, it *Integration, items []Progress) (string, error) {
	n := 0
	var errs, unmatched []string
	bought := map[string][]Progress{}
	for _, p := range items {
		if len(p.StoreIDs) > 0 {
			for shop := range p.StoreIDs {
				bought[shop] = append(bought[shop], p)
			}
			continue
		}
		err := s.applyOne(ctx, it, p)
		switch {
		case errors.Is(err, errNoMatch):
			unmatched = append(unmatched, firstNonEmpty(p.Title, p.Identifier))
		case err != nil:
			errs = append(errs, fmt.Sprintf("%s: %v", firstNonEmpty(p.Title, p.Identifier), err))
		default:
			n++
		}
	}
	for _, shop := range slices.Sorted(maps.Keys(bought)) {
		added, un, es := s.ownGames(ctx, it, shop, bought[shop])
		n, unmatched, errs = n+added, append(unmatched, un...), append(errs, es...)
	}
	msg := fmt.Sprintf("%d updated", n)
	if len(unmatched) > 0 {
		msg += "; not found: " + strings.Join(unmatched, ", ")
	}
	if len(errs) > 0 {
		msg += "; " + strings.Join(errs, "; ")
		if n == 0 {
			return msg, errors.New(msg)
		}
	}
	return msg, nil
}

// findShow resolves the show of an episode: on TMDb when a key is set, else
// among the shows already stored with exactly that name.
func (s *Service) findShow(ctx context.Context, p Progress) (string, error) {
	if s.FindShow != nil {
		key := p.Title
		for _, k := range []string{"tvdb", "imdb", "tmdb"} {
			key += "|" + p.EpisodeIDs[k]
		}
		s.mu.Lock()
		id, ok := s.showCache[key]
		s.mu.Unlock()
		if ok {
			return id, nil
		}
		id, err := s.FindShow(ctx, p.EpisodeIDs, p.Title)
		if errors.Is(err, ErrNoShowFinder) {
			return s.storedShow(ctx, p)
		}
		if err != nil {
			return "", err
		}
		s.mu.Lock()
		if s.showCache == nil || len(s.showCache) > 500 {
			s.showCache = map[string]string{}
		}
		s.showCache[key] = id // misses too: players send many events per episode
		s.mu.Unlock()
		return id, nil
	}
	return s.storedShow(ctx, p)
}

// storedShow finds the show among those already stored, by its exact name.
func (s *Service) storedShow(ctx context.Context, p Progress) (string, error) {
	var ids []string
	rows, err := s.Store.DB.QueryContext(ctx, `SELECT identifier FROM metadata WHERE lot = 'show' AND source = 'tmdb' AND title = ? LIMIT 2`, p.Title)
	if err != nil {
		return "", err
	}
	defer rows.Close()
	for rows.Next() {
		var id string
		rows.Scan(&id)
		ids = append(ids, id)
	}
	if len(ids) != 1 {
		return "", nil
	}
	return ids[0], nil
}

func firstNonEmpty(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

func (s *Service) applyOne(ctx context.Context, it *Integration, p Progress) error {
	if p.Unmatched {
		return errNoMatch
	}
	var mid string
	if p.Lot == media.Show && p.Identifier == "" {
		id, err := s.findShow(ctx, p)
		if err != nil {
			return err
		}
		if id == "" {
			return errNoMatch
		}
		p.Source, p.Identifier = media.TMDB, id
	}
	if p.Identifier == "" && p.MatchTitle && p.Title != "" {
		err := s.Store.DB.QueryRowContext(ctx, `SELECT id FROM metadata WHERE title = ? AND lot IN ('manga','book','comic_book') ORDER BY created_on LIMIT 1`, p.Title).Scan(&mid)
		if err != nil {
			return errNoMatch
		}
	} else {
		if _, ok := media.ParseLot(string(p.Lot)); !ok || p.Identifier == "" {
			return fmt.Errorf("no usable id")
		}
		var err error
		mid, err = s.Store.EnsurePartial(ctx, media.SearchItem{Lot: p.Lot, Source: p.Source, Identifier: p.Identifier, Title: firstNonEmpty(p.Title, p.Identifier)})
		if err != nil {
			return err
		}
	}
	if s.EnsureDetails != nil {
		s.EnsureDetails(ctx, mid)
	}
	m, err := s.Store.Metadata(ctx, mid)
	if err != nil {
		return err
	}
	if p.OwnedOnly {
		owned, err := s.Store.SystemCollection(ctx, it.UserID, "owned")
		if err != nil {
			return err
		}
		return s.Store.AddToCollection(ctx, it.UserID, owned, "metadata", mid, nil)
	}
	if p.PodcastEpisode == 0 && p.EpisodeTitle != "" {
		for _, ep := range m.Specifics.PodcastEpisodes {
			if strings.EqualFold(strings.TrimSpace(ep.Title), strings.TrimSpace(p.EpisodeTitle)) {
				p.PodcastEpisode = ep.Number
				break
			}
		}
		if p.PodcastEpisode == 0 {
			return fmt.Errorf("episode %q not found", p.EpisodeTitle)
		}
	}
	return s.recordProgress(ctx, it, m, p)
}

// position is where in a work an update is (season/episode, volume/chapter, podcast episode).
func position(e store.SeenExtra) [5]float64 {
	return [5]float64{float64(e.Season), float64(e.Episode), float64(e.Volume), e.Chapter, float64(e.PodcastEpisode)}
}

func isPositional(e store.SeenExtra) bool { return position(e) != [5]float64{} }

func ahead(next, cur store.SeenExtra) bool {
	if next.PodcastEpisode > 0 {
		return next.PodcastEpisode != cur.PodcastEpisode // podcasts are heard in any order
	}
	a, b := position(next), position(cur)
	for i := range a {
		if a[i] != b[i] {
			return a[i] > b[i]
		}
	}
	return false
}

// recordProgress applies one update to the user's history. A history entry is one
// read- or watch-through: updates move its position forward and complete it,
// rather than adding an entry per episode or chapter.
//
//   - p.Overall: p.Progress is progress through the whole work (Kavita).
//   - positional update (episode, chapter, ...): p.Progress is progress through
//     that unit; only finished units count.
//   - otherwise (movie, book, audiobook): p.Progress is progress through the work.
func (s *Service) recordProgress(ctx context.Context, it *Integration, m *store.Metadata, p Progress) error {
	extra := store.SeenExtra{Season: p.Season, Episode: p.Episode, Chapter: p.Chapter, Volume: p.Volume, PodcastEpisode: p.PodcastEpisode}
	positional := isPositional(extra)
	var overall float64
	switch {
	case p.Overall:
		overall = p.Progress
	case positional:
		if p.Progress < it.MaxProgress {
			return nil
		}
		overall = store.ProgressFor(m, extra) // 0 when the total is unknown
	default:
		if p.Progress < it.MinProgress {
			return nil
		}
		overall = p.Progress
	}
	if overall <= 0 && !positional {
		return nil
	}
	done := overall >= it.MaxProgress
	if done {
		overall = 100
	}
	today := time.Now().Format("2006-01-02")
	cur := s.Store.LatestSeen(ctx, it.UserID, m.ID)

	if cur != nil && cur.State == media.InProgress {
		if positional {
			if !ahead(extra, cur.Extra) && !(done && !isPositional(cur.Extra)) {
				return nil // same place or behind: nothing new
			}
			cur.Extra.Season, cur.Extra.Episode, cur.Extra.Volume = extra.Season, extra.Episode, extra.Volume
			cur.Extra.Chapter, cur.Extra.PodcastEpisode = extra.Chapter, extra.PodcastEpisode
		} else if cur.Progress == overall {
			return nil
		}
		cur.Progress = overall
		if done {
			cur.State, cur.FinishedOn = media.Completed, today
		}
		return s.Store.UpdateSeen(ctx, *cur)
	}
	if cur != nil && cur.State == media.Completed {
		switch {
		case p.Overall && done:
			return nil // still finished
		case positional && !ahead(extra, cur.Extra) && position(extra) == position(cur.Extra):
			return nil // the last unit again
		case !positional && done && cur.FinishedOn == today:
			return nil // already recorded today
		}
	}
	if p.FinishOnly {
		return nil
	}
	x := store.Seen{UserID: it.UserID, MetadataID: m.ID, State: media.InProgress, Progress: overall, Extra: extra, StartedOn: today, ProviderWatchedOn: p.WatchedOn}
	if done {
		x.State, x.FinishedOn = media.Completed, today
	}
	_, err := s.Store.AddSeen(ctx, x)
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

// Wait before the first fetch and between fetches.
const (
	firstYank = 30 * time.Second
	everyYank = 10 * time.Minute
)

func (s *Service) yankLoop() {
	t := time.NewTimer(cmp.Or(s.first, firstYank))
	defer t.Stop()
	for range t.C {
		if s.stopIfUnused() {
			return
		}
		s.yankOnce(context.Background())
		t.Reset(cmp.Or(s.every, everyYank))
	}
}

// stopIfUnused ends the loop when no fetching integration is enabled. It
// decides under the lock, so one created at this moment still starts a loop.
func (s *Service) stopIfUnused() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.anyEnabled("yank") {
		s.yankRunning = false
		return true
	}
	return false
}

// YankRunning reports whether the fetch loop is alive.
func (s *Service) YankRunning() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.yankRunning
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
		y := s.yank(it.Provider)
		if y == nil {
			continue
		}
		if x, ok := y.(Seldom); ok && !s.due(ctx, it, x.Every()) {
			continue
		}
		msg, err := s.fetchOne(ctx, y, it)
		s.record(context.Background(), it, err, msg)
	}
}

// due reports whether a fetch that is made only every so often should run: the
// last good one is that long ago, and a failed one at least an hour.
func (s *Service) due(ctx context.Context, it *Integration, every time.Duration) bool {
	if every <= everyYank {
		return true
	}
	ago := func(ok string) time.Duration {
		var last string
		if s.Store.DB.QueryRowContext(ctx, `SELECT created_on FROM integration_log WHERE integration_id = ?`+ok+` ORDER BY created_on DESC LIMIT 1`, it.ID).Scan(&last) != nil {
			return every
		}
		return time.Since(db.ParseTime(last)) + everyYank/2 // the rounds are not exact
	}
	return ago(" AND ok = 1") >= every && ago("") >= min(every, time.Hour)
}

// fetchOne runs one fetch. A panic (an answer the code did not expect) is
// recorded as a failure instead of stopping the server.
func (s *Service) fetchOne(ctx context.Context, y Yank, it *Integration) (msg string, err error) {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Minute)
	defer cancel()
	defer func() {
		if p := recover(); p != nil {
			err = fmt.Errorf("unexpected answer: %v", p)
		}
	}()
	items, err := s.fetch(ctx, y, it, s.withSince(ctx, it))
	if err != nil {
		return "", err
	}
	return s.Apply(ctx, it, items)
}

// sessionKey is where the session of an integration with a login is, among its
// settings. No field can have this name.
const sessionKey = "_session"

func (s *Service) fetch(ctx context.Context, y Yank, it *Integration, settings map[string]string) ([]Progress, error) {
	l, ok := y.(WithLogin)
	if !ok {
		return y.Fetch(ctx, settings)
	}
	s.sessions.Lock()
	defer s.sessions.Unlock()
	// Somebody who leaves the page must not stop it between the service's new
	// session and keep.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Minute)
	defer cancel()
	now, err := s.get(ctx, it.ID) // another run may have changed the session meanwhile
	if err != nil {
		return nil, err
	}
	session := now.Settings[sessionKey]
	if session == "" {
		return nil, errors.New("log in again: create the integration anew")
	}
	return l.FetchAs(ctx, settings, json.RawMessage(session), func(v json.RawMessage) error {
		_, err := s.Store.DB.ExecContext(ctx, `UPDATE integration SET settings = json_set(settings, '$.`+sessionKey+`', ?) WHERE id = ?`, string(v), it.ID)
		return err
	})
}

// LoginURL is where users of an integration log in first, or "".
func (s *Service) LoginURL(provider string) string {
	if y, ok := s.yank(provider).(WithLogin); ok {
		return y.LoginURL()
	}
	return ""
}

// RunNow runs a yank integration immediately (from the settings page).
func (s *Service) RunNow(ctx context.Context, userID, id string) error {
	it, err := s.get(ctx, id)
	if err != nil || it.UserID != userID {
		return sql.ErrNoRows
	}
	y := s.yank(it.Provider)
	if y == nil {
		return fmt.Errorf("%s is turned off, or does not fetch", it.Provider)
	}
	items, err := s.fetch(ctx, y, it, it.Settings) // a manual run looks at everything again
	msg := ""
	if err == nil {
		msg, err = s.Apply(ctx, it, items)
	}
	s.record(ctx, it, err, msg)
	return err
}

// withSince adds "_since", the time of the last successful run, so fetching
// integrations can skip what they already reported.
func (s *Service) withSince(ctx context.Context, it *Integration) map[string]string {
	m := map[string]string{}
	for k, v := range it.Settings {
		m[k] = v
	}
	var last string
	if s.Store.DB.QueryRowContext(ctx, `SELECT created_on FROM integration_log WHERE integration_id = ? AND ok = 1 ORDER BY created_on DESC LIMIT 1`, it.ID).Scan(&last) == nil {
		if t := db.ParseTime(last); !t.IsZero() {
			m["_since"] = t.UTC().Format(time.RFC3339)
		}
	}
	return m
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
		p := s.pushTo(it.Provider)
		if p == nil {
			continue
		}
		go func(it *Integration) {
			ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
			defer cancel()
			var err error
			func() {
				defer func() {
					if r := recover(); r != nil {
						err = fmt.Errorf("unexpected answer: %v", r)
					}
				}()
				err = p.Push(ctx, it.Settings, ev)
			}()
			s.record(ctx, it, err, ev.Kind+" "+ev.Metadata.Title)
		}(it)
	}
}
