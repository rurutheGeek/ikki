//go:build live

package plugins

import (
	"context"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/rurutheGeek/ikki/internal/db"
	"github.com/rurutheGeek/ikki/internal/media"
	"github.com/rurutheGeek/ikki/internal/plugins"
	"github.com/rurutheGeek/ikki/internal/plugins/bridge"
	"github.com/rurutheGeek/ikki/internal/store"
)

// The Steam plugin, against Steam.
func TestSteam(t *testing.T) {
	program := filepath.Join(t.TempDir(), "ikki-plugin")
	if out, err := exec.Command("go", "build", "-o", program, "../cmd/ikki-plugin").CombinedOutput(); err != nil {
		t.Fatalf("%v %s", err, out)
	}
	d, err := db.Open(t.Context(), filepath.Join(t.TempDir(), "ikki.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	for lang, name := range map[string]string{"ja": "サイバーパンク2077", "en": "Cyberpunk 2077"} {
		set := &plugins.Set{BuiltIn: FS, Data: &store.Store{DB: d}, Runner: plugins.Runner{Program: program, Lang: lang}}
		set.Load()
		if err := set.SetState(t.Context(), "steam", plugins.State{On: true, Hosts: set.Get("steam").Hosts}); err != nil {
			t.Fatal(err)
		}
		no := func(string) bool { return false }
		steam := bridge.Collect(set, bridge.Own{Source: no, Integration: no, Importer: no, Platform: no}).Sources[0]
		ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
		defer cancel()
		found, err := steam.Search(ctx, media.VideoGame, "cyberpunk", 1)
		if err != nil || len(found.Items) == 0 || !strings.HasPrefix(found.Items[0].Image, "https://") {
			t.Fatalf("%+v %v", found, err)
		}
		x, err := steam.Details(ctx, media.VideoGame, "1091500")
		if err != nil || x.Title != name || !strings.HasPrefix(x.PublishDate, "2020-12-") || x.PublishYear != 2020 || len(x.Genres) == 0 || len(x.Description) < 50 || len(x.Images) < 2 {
			t.Fatalf("%+v %v", x, err)
		}
		t.Log(x.Title, x.PublishDate, x.Genres, x.Specifics.Platforms, x.FreeCreators, x.ProviderRating)
		if _, err := steam.Details(ctx, media.VideoGame, "1"); err != media.ErrNotFound {
			t.Fatal(err)
		}
		set.Stop("steam")
	}
}
