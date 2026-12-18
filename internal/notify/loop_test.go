package notify

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/rurutheGeek/ikki/internal/db"
	"github.com/rurutheGeek/ikki/internal/store"
)

func waitFor(t *testing.T, what string, cond func() bool) {
	t.Helper()
	for end := time.Now().Add(3 * time.Second); time.Now().Before(end); time.Sleep(5 * time.Millisecond) {
		if cond() {
			return
		}
	}
	t.Fatalf("timed out waiting: %s", what)
}

// NO-3: the monitor runs only while someone has a notification platform.
func TestMonitorRunsOnlyWhenUsed(t *testing.T) {
	firstRound, everyRound = 10*time.Millisecond, 10*time.Millisecond
	defer func() { firstRound, everyRound = time.Minute, 6*time.Hour }()
	ctx := context.Background()
	d, err := db.Open(ctx, filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	st := &store.Store{DB: d}
	u, _ := st.CreateUser(ctx, "u", "password1", "", "en")
	s := &Service{Store: st}

	s.EnsureMonitor()
	if s.Running() {
		t.Fatal("running with no platform")
	}
	if err := s.AddPlatform(ctx, u.ID, "ntfy", "", map[string]string{"topic": "x"}); err != nil {
		t.Fatal(err)
	}
	if !s.Running() {
		t.Fatal("not started by adding a platform")
	}
	ps, _ := s.Platforms(ctx, u.ID)
	s.SetPlatformDisabled(ctx, u.ID, ps[0].ID, true)
	waitFor(t, "stop after disabling", func() bool { return !s.Running() })
	s.SetPlatformDisabled(ctx, u.ID, ps[0].ID, false)
	if !s.Running() {
		t.Fatal("not started again by enabling")
	}
	s.DeletePlatform(ctx, u.ID, ps[0].ID)
	waitFor(t, "stop after deleting", func() bool { return !s.Running() })
}

// NO-4: a reminder is sent once on its day, not on every round.
func TestReminderOnce(t *testing.T) {
	ctx := context.Background()
	d, err := db.Open(ctx, filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	st := &store.Store{DB: d}
	u, _ := st.CreateUser(ctx, "u", "password1", "", "en")
	u.Preferences.Notifications.ReminderDue = true
	st.SetPreferences(ctx, u.ID, u.Preferences)
	var sent []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		sent = append(sent, string(b))
	}))
	defer srv.Close()
	s := &Service{Store: st}
	s.AddPlatform(ctx, u.ID, "ntfy", "", map[string]string{"url": srv.URL, "topic": "x"})
	rem, err := st.SystemCollection(ctx, u.ID, "reminders")
	if err != nil {
		t.Fatal(err)
	}
	today := time.Now().Format("2006-01-02")
	st.DB.Exec(`INSERT INTO collection_entity(id, collection_id, entity_lot, entity_id, information) VALUES ('ce1', ?, 'metadata', 'met_a', ?)`,
		rem, `{"Reminder":"`+today+`","Text":"watch the finale"}`)
	st.DB.Exec(`INSERT INTO collection_entity(id, collection_id, entity_lot, entity_id, information) VALUES ('ce2', ?, 'metadata', 'met_b', ?)`,
		rem, `{"Reminder":"2999-01-01","Text":"later"}`)
	s.reminders(ctx)
	s.reminders(ctx)
	if len(sent) != 1 || !strings.Contains(sent[0], "watch the finale") {
		t.Fatalf("sent = %q", sent)
	}
}
