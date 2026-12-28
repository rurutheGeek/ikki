package notify

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"log/slog"
	"slices"
	"sync"
	"time"

	"github.com/rurutheGeek/ikki/internal/db"
	"github.com/rurutheGeek/ikki/internal/i18n"
	"github.com/rurutheGeek/ikki/internal/store"
)

// Service sends notifications and runs the monitor. The monitor goroutine
// starts only while at least one notification platform exists.
type Service struct {
	Store   *store.Store
	Log     *slog.Logger
	BaseURL string
	// Refresh re-fetches details of a work and reports what changed.
	Refresh func(ctx context.Context, metadataID string) (Changes, error)

	mu      sync.Mutex
	running bool
	added   []Added
	off     map[string]bool // of ikki's own
}

// SetAdded replaces the platforms of plugins.
func (s *Service) SetAdded(ps []Added) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.added = ps
}

// SetOff says which of ikki's own platforms are turned off.
func (s *Service) SetOff(off map[string]bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.off = off
}

// Kinds are the platforms that can be used, ikki's own first.
func (s *Service) Kinds() []Added {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []Added
	for _, p := range Platforms {
		if !s.off[p.Lot] {
			out = append(out, p.added())
		}
	}
	return append(out, s.added...)
}

// Kind finds a platform by its name.
func (s *Service) Kind(lot string) (Added, bool) {
	for _, p := range s.Kinds() {
		if p.Lot == lot {
			return p, true
		}
	}
	return Added{}, false
}

func (s *Service) send(ctx context.Context, p PlatformRow, title, msg string) error {
	k, ok := s.Kind(p.Lot)
	if !ok {
		return fmt.Errorf("the platform %s is turned off or missing", p.Lot)
	}
	return k.Send(ctx, p.Settings, title, msg)
}

// Changes describes what changed in a work after a refresh.
type Changes struct {
	Title         string
	NewEpisodes   int
	StatusChanged string
	ReleasedToday bool
}

type PlatformRow struct {
	ID          string
	UserID      string
	Lot         string
	Description string
	Settings    map[string]string
	IsDisabled  bool
	CreatedOn   string
}

func (s *Service) Platforms(ctx context.Context, userID string) ([]PlatformRow, error) {
	rows, err := s.Store.DB.QueryContext(ctx, `SELECT id, user_id, lot, coalesce(description,''), settings, is_disabled, created_on
		FROM notification_platform WHERE user_id = ? ORDER BY created_on`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []PlatformRow
	for rows.Next() {
		var p PlatformRow
		var settings string
		rows.Scan(&p.ID, &p.UserID, &p.Lot, &p.Description, &settings, &p.IsDisabled, &p.CreatedOn)
		json.Unmarshal([]byte(settings), &p.Settings)
		out = append(out, p)
	}
	return out, rows.Err()
}

func (s *Service) AddPlatform(ctx context.Context, userID, lot, desc string, settings map[string]string) error {
	k, ok := s.Kind(lot)
	if !ok {
		return fmt.Errorf("unknown platform")
	}
	for _, f := range k.Fields {
		if f.Required && settings[f.Name] == "" {
			return fmt.Errorf("missing %s", f.Name)
		}
	}
	b, _ := json.Marshal(settings)
	_, err := s.Store.DB.ExecContext(ctx, `INSERT INTO notification_platform(id, user_id, lot, description, settings) VALUES (?,?,?,?,?)`,
		db.NewID("ntf"), userID, lot, desc, string(b))
	if err == nil {
		s.EnsureMonitor()
	}
	return err
}

func (s *Service) DeletePlatform(ctx context.Context, userID, id string) error {
	_, err := s.Store.DB.ExecContext(ctx, `DELETE FROM notification_platform WHERE id = ? AND user_id = ?`, id, userID)
	return err
}

func (s *Service) SetPlatformDisabled(ctx context.Context, userID, id string, disabled bool) error {
	_, err := s.Store.DB.ExecContext(ctx, `UPDATE notification_platform SET is_disabled = ? WHERE id = ? AND user_id = ?`, disabled, id, userID)
	if err == nil && !disabled {
		s.EnsureMonitor() // turned back on
	}
	return err
}

func (s *Service) TestPlatform(ctx context.Context, userID, id string) error {
	ps, err := s.Platforms(ctx, userID)
	if err != nil {
		return err
	}
	for _, p := range ps {
		if p.ID == id {
			return s.send(ctx, p, "ikki", "Test notification")
		}
	}
	return sql.ErrNoRows
}

// ToUser stores a notification for a user and sends it to all of their
// enabled platforms.
func (s *Service) ToUser(ctx context.Context, userID string, n store.Notification) {
	if ps := s.keep(ctx, userID, n); len(ps) > 0 {
		s.sendAll(ctx, ps, n)
	}
}

// keep stores a notification and returns the platforms it is still to be sent to.
func (s *Service) keep(ctx context.Context, userID string, n store.Notification) []PlatformRow {
	ps, err := s.Platforms(ctx, userID)
	if err != nil {
		return nil
	}
	ps = slices.DeleteFunc(ps, func(p PlatformRow) bool { return p.IsDisabled })
	if err := s.Store.AddNotification(ctx, userID, n, len(ps) > 0); err != nil && s.Log != nil {
		s.Log.Warn("notification not stored", "err", err)
	}
	return ps
}

func (s *Service) sendAll(ctx context.Context, ps []PlatformRow, n store.Notification) {
	msg := n.Message
	if path := n.Path(); path != "" {
		msg += "\n" + s.BaseURL + path
	}
	for _, p := range ps {
		if err := s.send(ctx, p, "ikki", msg); err != nil {
			s.Log.Warn("notification failed", "platform", p.Lot, "err", err)
		}
	}
}

// Event tells a user what actor did: a new review, or with commentID a reply to one.
func (s *Service) Event(ctx context.Context, userID, actor string, rv *store.Review, commentID string) {
	u, err := s.Store.User(ctx, userID)
	if err != nil {
		return
	}
	n := store.Notification{Kind: store.NotifyNewReview, EntityLot: rv.EntityLot, EntityID: rv.EntityID, ReviewID: rv.ID, CommentID: commentID}
	text, on := "notify.msg.new_review", u.Preferences.Notifications.NewReview
	if commentID != "" {
		n.Kind, text, on = store.NotifyReviewReply, "notify.msg.thread_reply", u.Preferences.Notifications.ReviewReply
		if rv.UserID == userID {
			text = "notify.msg.review_reply"
		}
	}
	if !on {
		return
	}
	n.Message = i18n.T(u.Preferences.Language, text, actor, s.title(ctx, rv.EntityLot, rv.EntityID))
	if ps := s.keep(ctx, userID, n); len(ps) > 0 {
		go s.sendAll(context.Background(), ps, n)
	}
}

// NewWork tells the followers of a person about a new work of theirs. Somebody
// who follows two who made it is told once.
func (s *Service) NewWork(ctx context.Context, p *store.Person, w store.NewWork) {
	users, err := s.Store.Followers(ctx, p.ID)
	if err != nil {
		s.Log.Error("followers", "err", err)
		return
	}
	for _, id := range users {
		u, err := s.Store.User(ctx, id)
		if err != nil || u.IsDisabled || !u.Preferences.Notifications.NewWork || s.Store.Told(ctx, id, store.NotifyNewWork, w.MetadataID) {
			continue
		}
		lang := u.Preferences.Language
		m, err := s.Store.Metadata(store.WithTitleLang(ctx, lang), w.MetadataID)
		if err != nil {
			continue
		}
		msg := i18n.T(lang, "notify.msg.new_work", p.Name, m.Title)
		if w.Release != "" {
			msg = i18n.T(lang, "notify.msg.new_work_on", p.Name, m.Title, w.Release)
		}
		s.ToUser(ctx, id, store.Notification{Kind: store.NotifyNewWork, Message: msg, EntityLot: "metadata", EntityID: m.ID})
	}
}

// title names what a notification is about.
func (s *Service) title(ctx context.Context, lot, id string) string {
	switch lot {
	case "metadata":
		if m, err := s.Store.Metadata(ctx, id); err == nil {
			return m.Title
		}
	case "metadata_group":
		if g, err := s.Store.Group(ctx, id); err == nil {
			return g.Title
		}
	case "person":
		if p, err := s.Store.Person(ctx, id); err == nil {
			return p.Name
		}
	case "collection":
		if c, err := s.Store.Collection(ctx, id); err == nil {
			return c.Name
		}
	}
	return ""
}

// EnsureMonitor starts the monitor loop if any platform exists and it is not running.
func (s *Service) EnsureMonitor() {
	var n int
	s.Store.DB.QueryRow(`SELECT count(*) FROM notification_platform WHERE is_disabled = 0`).Scan(&n)
	if n == 0 {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.running {
		return
	}
	s.running = true
	go s.loop()
}

// Wait before the first round and between rounds (variables for tests).
var (
	firstRound = time.Minute
	everyRound = 6 * time.Hour
)

func (s *Service) loop() {
	t := time.NewTimer(firstRound)
	defer t.Stop()
	for range t.C {
		if s.stopIfUnused() {
			return
		}
		s.safeRound()
		t.Reset(everyRound)
	}
}

// stopIfUnused ends the loop when nobody wants notifications. It decides
// under the lock, so a platform added at this moment still starts a new loop.
func (s *Service) stopIfUnused() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	var n int
	s.Store.DB.QueryRow(`SELECT count(*) FROM notification_platform WHERE is_disabled = 0`).Scan(&n)
	if n == 0 {
		s.running = false
		return true
	}
	return false
}

// Running reports whether the background loop is alive.
func (s *Service) Running() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.running
}

// safeRound runs one round; a panic while refreshing a work is logged
// instead of stopping the server.
func (s *Service) safeRound() {
	defer func() {
		if p := recover(); p != nil && s.Log != nil {
			s.Log.Error("notification round failed", "panic", p)
		}
	}()
	s.runOnce(context.Background())
}

// runOnce refreshes monitored works and sends due reminders.
func (s *Service) runOnce(ctx context.Context) {
	ctx, cancel := context.WithTimeout(ctx, time.Hour)
	defer cancel()
	// works that someone monitors or is in the middle of
	rows, err := s.Store.DB.QueryContext(ctx, `SELECT DISTINCT ce.entity_id FROM collection_entity ce JOIN collection c ON c.id = ce.collection_id
		WHERE ce.entity_lot = 'metadata' AND c.system_name IN ('monitoring','in_progress','watchlist')`)
	if err != nil {
		return
	}
	var ids []string
	for rows.Next() {
		var id string
		rows.Scan(&id)
		ids = append(ids, id)
	}
	rows.Close()
	for _, id := range ids {
		if ctx.Err() != nil || s.Refresh == nil {
			break
		}
		ch, err := s.Refresh(ctx, id)
		if err != nil {
			continue
		}
		if ch.NewEpisodes == 0 && ch.StatusChanged == "" && !ch.ReleasedToday {
			continue
		}
		s.notifyTrackers(ctx, id, ch)
		time.Sleep(time.Second)
	}
	s.reminders(ctx)
}

func (s *Service) notifyTrackers(ctx context.Context, metadataID string, ch Changes) {
	rows, err := s.Store.DB.QueryContext(ctx, `SELECT DISTINCT c.user_id FROM collection_entity ce JOIN collection c ON c.id = ce.collection_id
		WHERE ce.entity_lot = 'metadata' AND ce.entity_id = ? AND c.system_name IN ('monitoring','in_progress','watchlist')`, metadataID)
	if err != nil {
		return
	}
	var users []string
	for rows.Next() {
		var u string
		rows.Scan(&u)
		users = append(users, u)
	}
	rows.Close()
	for _, uid := range users {
		u, err := s.Store.User(ctx, uid)
		if err != nil {
			continue
		}
		n, lang := u.Preferences.Notifications, u.Preferences.Language
		tell := func(kind, msg string) {
			s.ToUser(ctx, uid, store.Notification{Kind: kind, Message: msg, EntityLot: "metadata", EntityID: metadataID})
		}
		if ch.NewEpisodes > 0 && n.NewEpisode {
			tell(store.NotifyNewEpisode, i18n.T(lang, "notify.msg.new_episode", ch.Title, ch.NewEpisodes))
		}
		if ch.StatusChanged != "" && n.StatusChanged {
			tell(store.NotifyStatusChanged, i18n.T(lang, "notify.msg.status_changed", ch.Title, i18n.Status(lang, ch.StatusChanged)))
		}
		if ch.ReleasedToday && n.ReleaseDate {
			tell(store.NotifyReleased, i18n.T(lang, "notify.msg.released", ch.Title))
		}
	}
}

// reminders sends reminders whose date is today (Reminders collection, "Reminder" field).
func (s *Service) reminders(ctx context.Context) {
	today := time.Now().Format("2006-01-02")
	rows, err := s.Store.DB.QueryContext(ctx, `SELECT c.user_id, ce.entity_lot, ce.entity_id, ce.information FROM collection_entity ce
		JOIN collection c ON c.id = ce.collection_id WHERE c.system_name = 'reminders'`)
	if err != nil {
		return
	}
	type rem struct{ user, lot, id, text string }
	var due []rem
	for rows.Next() {
		var r rem
		var info string
		rows.Scan(&r.user, &r.lot, &r.id, &info)
		var m map[string]string
		json.Unmarshal([]byte(info), &m)
		if m["Reminder"] == today {
			r.text = m["Text"]
			due = append(due, r)
		}
	}
	rows.Close()
	for _, r := range due {
		key := "reminder:" + r.user + ":" + r.id + ":" + today
		var n int
		s.Store.DB.QueryRowContext(ctx, `SELECT count(*) FROM cache WHERE key = ?`, key).Scan(&n)
		if n > 0 {
			continue
		}
		s.Store.DB.ExecContext(ctx, `INSERT INTO cache(key, value, expires_on) VALUES (?, '1', ?)`, key, db.FormatTime(time.Now().Add(48*time.Hour)))
		u, err := s.Store.User(ctx, r.user)
		if err != nil || !u.Preferences.Notifications.ReminderDue {
			continue
		}
		title := s.title(ctx, r.lot, r.id)
		if title == "" {
			title = r.id
		}
		s.ToUser(ctx, r.user, store.Notification{Kind: store.NotifyReminder, EntityLot: r.lot, EntityID: r.id,
			Message: i18n.T(u.Preferences.Language, "notify.msg.reminder", title, r.text)})
	}
	s.Store.DB.ExecContext(ctx, `DELETE FROM cache WHERE expires_on < ?`, db.Now())
}
