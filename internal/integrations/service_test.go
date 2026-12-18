package integrations

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/rurutheGeek/ikki/internal/db"
	"github.com/rurutheGeek/ikki/internal/media"
	"github.com/rurutheGeek/ikki/internal/store"
)

func newService(t *testing.T) (*Service, *Integration, context.Context) {
	t.Helper()
	ctx := context.Background()
	d, err := db.Open(ctx, filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { d.Close() })
	st := &store.Store{DB: d}
	u, err := st.CreateUser(ctx, "u", "password1", "", "en")
	if err != nil {
		t.Fatal(err)
	}
	return &Service{Store: st}, &Integration{ID: "int_x", UserID: u.ID, MinProgress: 2, MaxProgress: 95}, ctx
}

func history(t *testing.T, s *Service, it *Integration, lot media.Lot, src media.Source, id string) []*store.Seen {
	t.Helper()
	mid, _ := s.Store.EnsurePartial(context.Background(), media.SearchItem{Lot: lot, Source: src, Identifier: id, Title: id})
	h, err := s.Store.History(context.Background(), it.UserID, mid)
	if err != nil {
		t.Fatal(err)
	}
	return h
}

func TestShowEpisodesMoveOneEntry(t *testing.T) {
	s, it, ctx := newService(t)
	s.Store.SaveDetails(ctx, media.Details{Lot: media.Show, Source: media.TMDB, Identifier: "1", Title: "Show",
		Specifics: media.Specifics{Seasons: []media.Season{{Number: 1, Episodes: []media.Episode{{Number: 1}, {Number: 2}}}}}})
	ep := func(e int, pr float64) Progress {
		return Progress{Lot: media.Show, Source: media.TMDB, Identifier: "1", Season: 1, Episode: e, Progress: pr}
	}
	if _, err := s.Apply(ctx, it, []Progress{ep(1, 40)}); err != nil {
		t.Fatal(err)
	}
	if h := history(t, s, it, media.Show, media.TMDB, "1"); len(h) != 0 {
		t.Fatalf("a half-watched episode must not be recorded: %d", len(h))
	}
	s.Apply(ctx, it, []Progress{ep(1, 100)})
	h := history(t, s, it, media.Show, media.TMDB, "1")
	if len(h) != 1 || h[0].State != media.InProgress || h[0].Extra.Episode != 1 || h[0].Progress != 50 {
		t.Fatalf("after episode 1: %+v", h[0])
	}
	s.Apply(ctx, it, []Progress{ep(1, 100)}) // replayed
	s.Apply(ctx, it, []Progress{ep(2, 97)})
	h = history(t, s, it, media.Show, media.TMDB, "1")
	if len(h) != 1 || h[0].State != media.Completed || h[0].Extra.Episode != 2 {
		t.Fatalf("after the last episode: %d %+v", len(h), h[0])
	}
	s.Apply(ctx, it, []Progress{ep(2, 100)})
	if h = history(t, s, it, media.Show, media.TMDB, "1"); len(h) != 1 {
		t.Fatalf("the last episode again must not add an entry: %d", len(h))
	}
}

func TestMovieProgress(t *testing.T) {
	s, it, ctx := newService(t)
	mv := func(pr float64) Progress {
		return Progress{Lot: media.Movie, Source: media.TMDB, Identifier: "129", Progress: pr}
	}
	s.Apply(ctx, it, []Progress{mv(1)})
	if h := history(t, s, it, media.Movie, media.TMDB, "129"); len(h) != 0 {
		t.Fatal("below the minimum must be ignored")
	}
	s.Apply(ctx, it, []Progress{mv(50)})
	s.Apply(ctx, it, []Progress{mv(96)})
	s.Apply(ctx, it, []Progress{mv(100)})
	h := history(t, s, it, media.Movie, media.TMDB, "129")
	if len(h) != 1 || h[0].State != media.Completed || h[0].Progress != 100 {
		t.Fatalf("movie: %d %+v", len(h), h[0])
	}
}

func TestOverallProgress(t *testing.T) {
	s, it, ctx := newService(t)
	s.Store.SaveDetails(ctx, media.Details{Lot: media.Manga, Source: media.AniList, Identifier: "30002", Title: "Berserk"})
	rd := func(ch float64, pr float64) Progress {
		return Progress{Lot: media.Manga, Source: media.AniList, Identifier: "30002", Chapter: ch, Progress: pr, Overall: true}
	}
	s.Apply(ctx, it, []Progress{rd(5, 30)})
	s.Apply(ctx, it, []Progress{rd(10, 60)})
	h := history(t, s, it, media.Manga, media.AniList, "30002")
	if len(h) != 1 || h[0].Extra.Chapter != 10 || h[0].Progress != 60 || h[0].State != media.InProgress {
		t.Fatalf("reading: %d %+v", len(h), h[0])
	}
	s.Apply(ctx, it, []Progress{rd(20, 100)})
	s.Apply(ctx, it, []Progress{rd(20, 100)})
	h = history(t, s, it, media.Manga, media.AniList, "30002")
	if len(h) != 1 || h[0].State != media.Completed {
		t.Fatalf("finished: %d %+v", len(h), h[0])
	}
	s.Apply(ctx, it, []Progress{rd(2, 5)}) // re-read from the start
	if h = history(t, s, it, media.Manga, media.AniList, "30002"); len(h) != 2 {
		t.Fatalf("a re-read starts a new entry: %d", len(h))
	}
}

// Players that send only episode IDs: the show is looked up, and the lookup
// is remembered (players send several events per episode).
func TestEpisodeIDsFindTheShow(t *testing.T) {
	s, it, ctx := newService(t)
	s.Store.SaveDetails(ctx, media.Details{Lot: media.Show, Source: media.TMDB, Identifier: "1396", Title: "Breaking Bad",
		Specifics: media.Specifics{Seasons: []media.Season{{Number: 1, Episodes: []media.Episode{{Number: 1}, {Number: 2}}}}}})
	calls := 0
	s.FindShow = func(ctx context.Context, ids map[string]string, title string) (string, error) {
		calls++
		if ids["tvdb"] == "349232" {
			return "1396", nil
		}
		return "", nil
	}
	ep := Progress{Lot: media.Show, Title: "Breaking Bad", EpisodeIDs: map[string]string{"tvdb": "349232"}, Season: 1, Episode: 1, Progress: 100}
	if _, err := s.Apply(ctx, it, []Progress{ep, ep}); err != nil {
		t.Fatal(err)
	}
	h := history(t, s, it, media.Show, media.TMDB, "1396")
	if len(h) != 1 || h[0].Extra.Episode != 1 {
		t.Fatalf("history = %+v", h)
	}
	if calls != 1 {
		t.Fatalf("looked up %d times", calls)
	}
	// unknown show: not a failure, nothing recorded
	msg, err := s.Apply(ctx, it, []Progress{{Lot: media.Show, Title: "Nope", EpisodeIDs: map[string]string{"tvdb": "1"}, Progress: 100}})
	if err != nil {
		t.Fatalf("unknown show counted as failure: %v %s", err, msg)
	}
	// without TMDb: a show already in ikki with exactly that name
	s.FindShow = nil
	ep.Episode = 2
	s.Apply(ctx, it, []Progress{ep})
	if h = history(t, s, it, media.Show, media.TMDB, "1396"); len(h) != 1 || h[0].State != media.Completed {
		t.Fatalf("without TMDb: %+v", h)
	}
}
