package store_test

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/rurutheGeek/ikki/internal/db"
	"github.com/rurutheGeek/ikki/internal/media"
	"github.com/rurutheGeek/ikki/internal/store"
)

func newStore(t *testing.T) *store.Store {
	t.Helper()
	d, err := db.Open(context.Background(), filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { d.Close() })
	return &store.Store{DB: d}
}

func TestReviewsVisibleToOthers(t *testing.T) {
	ctx := context.Background()
	s := newStore(t)
	a, err := s.CreateUser(ctx, "a", "password1", "", "en")
	if err != nil {
		t.Fatal(err)
	}
	if !a.IsAdmin() {
		t.Fatal("first user should be admin")
	}
	b, _ := s.CreateUser(ctx, "b", "password2", "", "ja")
	id, err := s.EnsurePartial(ctx, media.SearchItem{Lot: media.Anime, Source: media.AniList, Identifier: "1", Title: "X"})
	if err != nil {
		t.Fatal(err)
	}
	five := 100.0
	s.SaveReview(ctx, store.Review{UserID: a.ID, EntityLot: "metadata", EntityID: id, Rating: &five, Text: "great", Visibility: "public"})
	s.SaveReview(ctx, store.Review{UserID: a.ID, EntityLot: "metadata", EntityID: id, Text: "secret", Visibility: "private"})
	rs, err := s.EntityReviews(ctx, b.ID, "metadata", id)
	if err != nil {
		t.Fatal(err)
	}
	if len(rs) != 1 || rs[0].Text != "great" {
		t.Fatalf("b should see only the public review, got %+v", rs)
	}
	rs, _ = s.EntityReviews(ctx, a.ID, "metadata", id)
	if len(rs) != 2 {
		t.Fatalf("a should see both reviews, got %d", len(rs))
	}
	if _, err := s.AddComment(ctx, b.ID, rs[0].ID, "me too"); err != nil {
		t.Fatal(err)
	}
	three := 60.0
	s.SaveReview(ctx, store.Review{UserID: b.ID, EntityLot: "metadata", EntityID: id, Rating: &three, Visibility: "public"})
	diffs, err := s.RatingDifferences(ctx, a.ID, b.ID, 10)
	if err != nil || len(diffs) != 1 || diffs[0].Diff != 40 {
		t.Fatalf("diffs = %+v, %v", diffs, err)
	}
}

func TestSeenMovesCollections(t *testing.T) {
	ctx := context.Background()
	s := newStore(t)
	u, _ := s.CreateUser(ctx, "u", "password1", "", "en")
	id, _ := s.EnsurePartial(ctx, media.SearchItem{Lot: media.Manga, Source: media.AniList, Identifier: "2", Title: "Y"})
	wl, _ := s.SystemCollection(ctx, u.ID, "watchlist")
	s.AddToCollection(ctx, u.ID, wl, "metadata", id, nil)
	sid, err := s.AddSeen(ctx, store.Seen{UserID: u.ID, MetadataID: id, State: media.InProgress})
	if err != nil {
		t.Fatal(err)
	}
	in := func(system string) bool {
		cs, _ := s.EntityCollections(ctx, u.ID, "metadata", id)
		for _, c := range cs {
			if c.System == system {
				return true
			}
		}
		return false
	}
	if !in("in_progress") || in("watchlist") {
		t.Fatal("expected in progress, not watchlist")
	}
	x, _ := s.Seen(ctx, sid)
	x.State = media.Completed
	if err := s.UpdateSeen(ctx, *x); err != nil {
		t.Fatal(err)
	}
	if !in("completed") || in("in_progress") {
		t.Fatal("expected completed only")
	}
	items, total, err := s.UserMedia(ctx, u.ID, store.ListFilter{Lot: media.Manga, State: "completed"})
	if err != nil || total != 1 || items[0].Progress != 100 {
		t.Fatalf("list = %+v %d %v", items, total, err)
	}
}
