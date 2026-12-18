package translate

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
)

func TestSplitSentences(t *testing.T) {
	got := splitSentences(`He came. "Let's eat!" She said... Really?  Yes`)
	want := []string{"He came.", `"Let's eat!"`, "She said...", "Really?", "Yes"}
	if !slices.Equal(got, want) {
		t.Fatalf("got %q", got)
	}
}

func TestNeedsTranslation(t *testing.T) {
	for text, want := range map[string]bool{
		"A lawyer who defends anyone.":    true,
		"Café résumé naïve":               true,
		"弁護士の話。":                          false,
		"バンドマン要素 is there":                false,
		"中国で最も人気のある漫画":                    false,
		"漢字だけ":                            false,
		"1234 !!":                         false,
		"Kujou 九条 Taiza is a lawyer here": true,
	} {
		if got := NeedsTranslation(text); got != want {
			t.Errorf("NeedsTranslation(%q) = %v", text, got)
		}
	}
}

// fakeModel serves two small files and points the download at it.
func fakeModel(t *testing.T, bodies map[string]string) *int32 {
	t.Helper()
	var hits int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&hits, 1)
		name := r.URL.Path[strings.LastIndex(r.URL.Path, "/")+1:]
		if !strings.Contains(r.URL.Path, "/resolve/"+modelRevision+"/") {
			http.NotFound(w, r)
			return
		}
		io.WriteString(w, bodies[name])
	}))
	t.Cleanup(srv.Close)
	oldSrc, oldFiles := ModelSource, modelFiles
	t.Cleanup(func() { ModelSource, modelFiles = oldSrc, oldFiles })
	ModelSource = srv.URL
	modelFiles = nil
	for _, name := range []string{"a.json", "b.onnx"} {
		sum := sha256.Sum256([]byte("good " + name))
		modelFiles = append(modelFiles, struct {
			name, sha256 string
			size         int64
		}{name, hex.EncodeToString(sum[:]), int64(len("good " + name))})
	}
	return &hits
}

func TestDownloadChecksHashes(t *testing.T) {
	dir := t.TempDir()
	fakeModel(t, map[string]string{"a.json": "good a.json", "b.onnx": "evil b.onnx"})
	if err := Download(http.DefaultClient, dir); err == nil {
		t.Fatal("a file with the wrong hash was accepted")
	}
	if Installed(dir) {
		t.Fatal("a half download counts as installed")
	}
	if _, err := os.Stat(modelDir(dir) + "/b.onnx"); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("the bad file was kept")
	}
}

type fakeStore struct {
	on      atomic.Bool
	pending []Pending
	saved   map[string]string
}

func (f *fakeStore) TranslationEnabled(context.Context) (bool, error) { return f.on.Load(), nil }
func (f *fakeStore) PendingTranslations(context.Context, string, int) ([]Pending, int, error) {
	var out []Pending
	for _, p := range f.pending {
		if _, ok := f.saved[p.ID]; !ok {
			out = append(out, p)
		}
	}
	return out, len(out), nil
}
func (f *fakeStore) SaveTranslation(_ context.Context, id, _, _, text string) error {
	f.saved[id] = text
	return nil
}

// TestServiceDoesNothingWhileOff: no download, no files, and turning it off
// again removes the model.
func TestServiceDoesNothingWhileOff(t *testing.T) {
	dir := t.TempDir()
	hits := fakeModel(t, map[string]string{"a.json": "good a.json", "b.onnx": "good b.onnx"})
	st := &fakeStore{saved: map[string]string{}}
	s := &Service{DataDir: dir, Store: st, Log: slog.New(slog.DiscardHandler)}
	s.init()
	s.pass(context.Background())
	if atomic.LoadInt32(hits) != 0 || s.Status().State != StateOff {
		t.Fatalf("off: %d requests, state %s", *hits, s.Status().State)
	}
	if _, err := os.Stat(dir + "/models"); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("off: something was written")
	}

	st.on.Store(true)
	s.pass(context.Background())
	if !Installed(dir) || s.Status().State != StateIdle {
		t.Fatalf("on: installed %v, state %s", Installed(dir), s.Status().State)
	}

	st.on.Store(false)
	s.pass(context.Background())
	if _, err := os.Stat(modelDir(dir)); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("turning translation off kept the model")
	}
}
