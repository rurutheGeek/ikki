package transfer

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"path/filepath"
	"testing"
	"time"

	"github.com/rurutheGeek/ikki/internal/db"
	"github.com/rurutheGeek/ikki/internal/providers/common"
	"github.com/rurutheGeek/ikki/internal/store"
)

func fillJobs(t *testing.T, works int) (*Jobs, *[]time.Duration) {
	t.Helper()
	d, err := db.Open(context.Background(), filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { d.Close() })
	exec := func(q string, args ...any) {
		t.Helper()
		if _, err := d.Exec(q, args...); err != nil {
			t.Fatal(err)
		}
	}
	exec(`INSERT INTO user(id, name) VALUES ('u1','a'), ('u2','b')`)
	for i := range works {
		id := fmt.Sprintf("met_%d", i)
		exec(`INSERT INTO metadata(id, lot, source, identifier, title, is_partial) VALUES (?,'manga','anilist',?,?,1)`, id, id, id)
		for _, u := range []string{"u1", "u2"} {
			exec(`INSERT INTO user_to_entity(user_id, entity_id, entity_lot) VALUES (?,?,'metadata')`, u, id)
		}
	}
	// In nobody's library: must be left alone.
	exec(`INSERT INTO metadata(id, lot, source, identifier, title, is_partial) VALUES ('met_other','manga','anilist','o','o',1)`)
	var slept []time.Duration
	j := &Jobs{Store: &store.Store{DB: d}, Log: slog.New(slog.NewTextHandler(io.Discard, nil))}
	j.sleep = func(d time.Duration) { slept = append(slept, d) }
	return j, &slept
}

// A provider that answers "too many requests" is asked again after the time it named.
func TestFillWaitsWhenTheProviderIsBusy(t *testing.T) {
	j, slept := fillJobs(t, 3)
	calls := map[string]int{}
	j.FillDetails = func(_ context.Context, id string) error {
		calls[id]++
		switch {
		case id == "met_0" && calls[id] < 3:
			return fmt.Errorf("wrapped: %w", &common.StatusError{Code: 429, RetryAfter: 30 * time.Second})
		case id == "met_1":
			return errors.New("broken work") // not worth retrying, and must not stop the rest
		}
		return nil
	}
	j.fill(context.Background(), []string{"met_0", "met_1", "met_2"})
	if calls["met_0"] != 3 || calls["met_1"] != 1 || calls["met_2"] != 1 {
		t.Fatalf("calls = %v", calls)
	}
	if len(*slept) != 5 || (*slept)[0] != 31*time.Second || (*slept)[1] != 31*time.Second {
		t.Fatalf("slept = %v", *slept)
	}
}

func TestFillGivesUpOnAProviderThatStaysBusy(t *testing.T) {
	j, _ := fillJobs(t, 1)
	calls := 0
	j.FillDetails = func(context.Context, string) error { calls++; return &common.StatusError{Code: 503} }
	j.fill(context.Background(), []string{"met_0"})
	if calls != fillAttempts {
		t.Fatalf("calls = %d", calls)
	}
}

// After a restart the works that still lack details are fetched, once each.
func TestResumeFetchesWhatIsLeft(t *testing.T) {
	j, _ := fillJobs(t, 3)
	got := make(chan string, 10)
	j.FillDetails = func(_ context.Context, id string) error { got <- id; return nil }
	if _, err := j.Store.DB.Exec(`UPDATE metadata SET is_partial = 0 WHERE id = 'met_1'`); err != nil {
		t.Fatal(err)
	}
	j.Resume(context.Background())
	seen := map[string]bool{}
	for range 2 {
		select {
		case id := <-got:
			seen[id] = true
		case <-time.After(5 * time.Second):
			t.Fatal("not resumed")
		}
	}
	time.Sleep(50 * time.Millisecond)
	if !seen["met_0"] || !seen["met_2"] || len(got) != 0 {
		t.Fatalf("seen = %v, %d more", seen, len(got))
	}
}

// TR-10: something recorded on a work that lacks its details has them fetched,
// without a restart. Many at once start one fetch.
func TestNudge(t *testing.T) {
	j, _ := fillJobs(t, 2)
	got := make(chan string, 10)
	j.FillDetails = func(ctx context.Context, id string) error {
		j.Store.DB.ExecContext(ctx, `UPDATE metadata SET is_partial = 0 WHERE id = ?`, id)
		got <- id
		return nil
	}
	j.sleep = func(time.Duration) { time.Sleep(20 * time.Millisecond) }
	j.Store.Incomplete = j.Nudge
	j.Store.DB.Exec(`DELETE FROM user_to_entity WHERE entity_id = 'met_1'`)
	for range 5 {
		j.Store.TouchUserEntity(context.Background(), "u1", "metadata", "met_other")
	}
	seen := map[string]bool{}
	for range 2 {
		select {
		case id := <-got:
			seen[id] = true
		case <-time.After(5 * time.Second):
			t.Fatal("nothing fetched")
		}
	}
	j.Store.TouchUserEntity(context.Background(), "u1", "metadata", "met_other") // complete by now
	time.Sleep(100 * time.Millisecond)
	if !seen["met_0"] || !seen["met_other"] || len(got) != 0 {
		t.Fatalf("seen = %v, %d more", seen, len(got))
	}
}
