package integrations

import (
	"context"
	"encoding/json"
	"errors"
	"sync"
	"testing"
)

type fakeLogin struct {
	mu   sync.Mutex
	now  string // the only session that is good
	n    int
	seen []error
}

func (f *fakeLogin) Provider() string { return "fake_login" }
func (f *fakeLogin) Fields() []Field  { return []Field{{Name: "code", Type: "code", Required: true}} }
func (f *fakeLogin) LoginURL() string { return "https://a.example" }
func (f *fakeLogin) Fetch(context.Context, map[string]string) ([]Progress, error) {
	return nil, errors.New("fetched without the session")
}
func (f *fakeLogin) Login(context.Context, map[string]string) (json.RawMessage, error) {
	f.now = `"s0"`
	return json.RawMessage(f.now), nil
}
func (f *fakeLogin) FetchAs(ctx context.Context, _ map[string]string, session json.RawMessage, keep func(json.RawMessage) error) ([]Progress, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if string(session) != f.now {
		return nil, errors.New("an old session: " + string(session))
	}
	f.n++
	f.now = `"s` + string(rune('0'+f.n)) + `"`
	f.seen = append(f.seen, ctx.Err())
	return nil, keep(json.RawMessage(f.now))
}

// IN-13: runs at the same time do not use a session twice, and one whose
// caller has gone still keeps the new session.
func TestSessions(t *testing.T) {
	s, it, _ := newService(t)
	f := &fakeLogin{}
	s.Register(f)
	id, err := s.Create(t.Context(), it.UserID, "fake_login", "", map[string]string{"code": "x"}, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	for range 4 {
		wg.Go(func() {
			if err := s.RunNow(t.Context(), it.UserID, id); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	in, err := s.get(t.Context(), id)
	if err != nil {
		t.Fatal(err)
	}
	gone, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := s.fetch(gone, f, in, in.Settings); err != nil {
		t.Error(err)
	}
	in, _ = s.get(t.Context(), id)
	if in.Settings["code"] != "" || in.Settings[sessionKey] != `"s5"` || len(f.seen) != 5 {
		t.Errorf("kept %v after %d runs", in.Settings, len(f.seen))
	}
}
