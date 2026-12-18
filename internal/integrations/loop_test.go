package integrations

import (
	"testing"
	"time"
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

// IN-5: the fetch loop runs only while a fetching integration is enabled.
func TestYankRunsOnlyWhenUsed(t *testing.T) {
	firstYank, everyYank = 10*time.Millisecond, 10*time.Millisecond
	defer func() { firstYank, everyYank = 30*time.Second, 10*time.Minute }()
	s, it, ctx := newService(t)
	s.Register(NewKavitaYank(), NewJellyfinSink())
	s.EnsureYank()
	if s.YankRunning() {
		t.Fatal("running with no integration")
	}
	if _, err := s.Create(ctx, it.UserID, "jellyfin_sink", "", nil, 0, 0); err != nil {
		t.Fatal(err)
	}
	if s.YankRunning() {
		t.Fatal("a webhook integration started the fetch loop")
	}
	id, err := s.Create(ctx, it.UserID, "kavita", "", map[string]string{"base_url": "http://127.0.0.1:1", "api_key": "k"}, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	if !s.YankRunning() {
		t.Fatal("not started by creating a fetching integration")
	}
	s.SetDisabled(ctx, it.UserID, id, true)
	waitFor(t, "stop after disabling", func() bool { return !s.YankRunning() })
	s.SetDisabled(ctx, it.UserID, id, false)
	if !s.YankRunning() {
		t.Fatal("not started again by enabling")
	}
	s.Delete(ctx, it.UserID, id)
	waitFor(t, "stop after deleting", func() bool { return !s.YankRunning() })
}
