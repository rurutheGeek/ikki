package main

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/rurutheGeek/ikki/internal/media"
	"github.com/rurutheGeek/ikki/internal/providers/common"
)

// countingSource stands for MangaUpdates.
type countingSource struct {
	fakeSource
	volumes int
	err     error
	known   []string
}

func (c *countingSource) Volumes(_ context.Context, _ media.Details, known string) (string, int, error) {
	c.known = append(c.known, known)
	return "mu1", c.volumes, c.err
}

// TestReleasedOnCardsAndPages: UI-6.
func TestReleasedOnCardsAndPages(t *testing.T) {
	a := newApp(t)
	a.srv.Registry.Set(media.AniList, fakeSource{media.AniList, []media.Lot{media.Anime, media.Manga}, map[string]media.Details{
		"go":   {Lot: media.Manga, Title: "Goes On", ProductionStatus: "releasing", PublishYear: 2019},
		"done": {Lot: media.Manga, Title: "Is Over", ProductionStatus: "finished", Specifics: media.Specifics{Volumes: 33, Chapters: 324}},
		"air": {Lot: media.Anime, Title: "On Air", ProductionStatus: "releasing", Specifics: media.Specifics{Episodes: 25,
			AiringSchedule: []media.AiringEpisode{{Episode: 13, AiringAt: time.Now().Add(48 * time.Hour).UTC().Format(time.RFC3339)}}}},
	}})
	mu := &countingSource{fakeSource: fakeSource{src: media.MangaUpdates, lots: []media.Lot{media.Manga}}, volumes: 18}
	a.srv.Registry.Set(media.MangaUpdates, mu)
	c := a.client()
	u := c.signup("ann")
	ctx := context.Background()

	ids := map[string]string{"go": c.open("manga", "go"), "done": c.open("manga", "done"), "air": c.open("anime", "air")}
	mustContain(t, c.get("/item/"+ids["go"]).Body, "<span>18 volumes so far</span>")
	mustContain(t, c.get("/item/"+ids["go"]).Body, `<span class="badge gray">Publishing</span>`)
	mustContain(t, c.get("/item/"+ids["done"]).Body, "<span>33 volumes</span><span>324 chapters</span>")
	mustContain(t, c.get("/item/"+ids["air"]).Body, "<span>12 of 25 episodes</span>")
	if len(mu.known) != 1 {
		t.Fatalf("asked %d times; a counted manga and an anime are not asked for", len(mu.known))
	}
	for _, id := range ids {
		if r := c.post("/item/"+id+"/seen", "state", "in_progress"); r.Code != 303 {
			t.Fatal(r.Code, r.Body)
		}
	}
	list := c.get("/media/manga").Body
	mustContain(t, list, "<span>2019</span><span>18 volumes so far</span>")
	mustContain(t, list, "<span>33 volumes, Finished</span>")
	mustContain(t, c.get("/media/anime").Body, "<span>12 of 25 episodes</span>")

	// the newest volume is not the end of a manga that goes on
	at := func(id, volume string) string {
		if r := c.post("/item/"+id+"/quick", "do", "progress", "volume", volume); r.Code != 200 {
			t.Fatal(r.Code, r.Body)
		}
		return string(a.st.LatestSeen(ctx, u.ID, id).State)
	}
	if got := at(ids["go"], "18"); got != "in_progress" {
		t.Fatalf("the newest volume of a manga that goes on made it %s", got)
	}
	if got := at(ids["done"], "33"); got != "completed" {
		t.Fatalf("the last volume left it %s", got)
	}

	// later there is one more; then the source is down, and the count stays
	mu.volumes = 19
	if err := a.srv.RefreshReleased(ctx, ids["go"]); err != nil {
		t.Fatal(err)
	}
	mustContain(t, c.get("/media/manga").Body, "19 volumes so far")
	if last := mu.known[len(mu.known)-1]; last != "mu1" {
		t.Fatalf("searched again although it was known: %q", last)
	}
	due := func() string {
		a.st.DB.Exec(`UPDATE metadata SET released_checked_on = '2020-01-01T00:00:00.000Z'`)
		err := a.srv.RefreshReleased(ctx, ids["go"])
		xs, _ := a.st.ReleasedDue(ctx, time.Hour)
		if (mu.err != nil && !errors.Is(mu.err, media.ErrNotFound)) != (err != nil) {
			t.Fatalf("error = %v", err)
		}
		return strings.Join(xs, " ")
	}
	mu.err = &common.StatusError{Code: 503, Msg: "down"}
	if !strings.Contains(due(), ids["go"]) {
		t.Fatal("not asked again after a failure")
	}
	mustContain(t, c.get("/media/manga").Body, "19 volumes so far")
	mu.err = media.ErrNotFound
	if strings.Contains(due(), ids["go"]) {
		t.Fatal("asked every hour although it is not there")
	}
	mustContain(t, c.get("/media/manga").Body, "<span>Publishing</span>")
}
