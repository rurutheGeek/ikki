package integrations

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/rurutheGeek/ikki/internal/db"
	"github.com/rurutheGeek/ikki/internal/media"
	"github.com/rurutheGeek/ikki/internal/store"
)

// IN-8 to IN-11: the games of a store go to the Owned collection.
func TestGamesOfAStore(t *testing.T) {
	s, it, ctx := newService(t)
	owned := func() string {
		t.Helper()
		var out []string
		rows, err := s.Store.DB.Query(`SELECT m.source || ':' || m.identifier FROM collection_entity e JOIN collection c ON c.id = e.collection_id
			JOIN metadata m ON m.id = e.entity_id WHERE c.user_id = ? AND c.system_name = 'owned' ORDER BY 1`, it.UserID)
		if err != nil {
			t.Fatal(err)
		}
		defer rows.Close()
		for rows.Next() {
			var x string
			rows.Scan(&x)
			out = append(out, x)
		}
		return strings.Join(out, " ")
	}
	work := func(src media.Source, id, title string) string {
		t.Helper()
		m, err := s.Store.EnsurePartial(ctx, media.SearchItem{Lot: media.VideoGame, Source: src, Identifier: id, Title: title})
		if err != nil {
			t.Fatal(err)
		}
		return m
	}
	inLibrary := func(id string) { s.Store.TouchUserEntity(ctx, it.UserID, "metadata", id) }
	game := func(app, title string) Progress {
		return Progress{Lot: media.VideoGame, Source: "steam", Identifier: app, Title: title, StoreIDs: map[string]string{"steam": app}}
	}
	apply := func(want string, items ...Progress) {
		t.Helper()
		if msg, err := s.Apply(ctx, it, items); err != nil || msg != want {
			t.Errorf("apply = %q %v, want %q", msg, err, want)
		}
	}
	var asked []string
	var down error
	s.FindGames = func(_ context.Context, shop string, numbers []string, titles map[string]string) (map[string][]string, error) {
		asked = append(asked, shop+" "+strings.Join(numbers, ","))
		return map[string][]string{"620": {"72"}, "72850": {"472", "473"}, "10": {"99"}, "8": {"800"}}, down
	}

	// IN-8: the work the user has, the one on IGDB, one of the same title, the store's own
	inLibrary(work(media.IGDB, "473", "Skyrim")) // the second that IGDB names
	inLibrary(work(media.IGDB, "5000", "Tiny Game"))
	all := []Progress{game("620", "Portal 2"), game("72850", "The Elder Scrolls V: Skyrim"), game("30", "TINY game"), game("40", "Nobody Knows")}
	apply("4 updated", all...)
	if got := owned(); got != "igdb:473 igdb:5000 igdb:72 steam:40" {
		t.Errorf("owned = %s", got)
	}

	// IN-9: every game is looked up and added once; what the user took out stays out
	portal, _ := s.Store.MetadataBySource(ctx, media.IGDB, media.VideoGame, "72")
	if err := s.Store.ForgetMetadata(ctx, it.UserID, portal.ID); err != nil {
		t.Fatal(err)
	}
	list, _ := s.Store.SystemCollection(ctx, it.UserID, "owned")
	s.Store.RemoveFromCollection(ctx, list, "metadata", work("steam", "40", ""))
	apply("0 updated", all...)
	if got := owned(); got != "igdb:473 igdb:5000" || len(asked) != 1 {
		t.Errorf("owned = %s, asked %q", got, asked)
	}

	// IN-10: a work deleted before the store was connected stays out, one recorded again does not
	gone := work(media.IGDB, "99", "Counter-Strike")
	inLibrary(gone)
	s.Store.ForgetMetadata(ctx, it.UserID, gone)
	apply("0 updated", game("10", "Counter-Strike"))
	if got := owned(); strings.Contains(got, "igdb:99") {
		t.Errorf("owned = %s", got)
	}
	s.Store.DB.Exec(`DELETE FROM store_item WHERE item = '10'`)
	inLibrary(gone)
	apply("1 updated", game("10", "Counter-Strike"))

	// what somebody wrote into the collection stays
	s.Store.AddToCollection(ctx, it.UserID, list, "metadata", gone, map[string]string{"Note": "boxed"})
	s.Store.DB.Exec(`DELETE FROM store_item WHERE item = '10'`)
	apply("0 updated", game("10", "Counter-Strike"))
	es, _, _ := s.Store.CollectionEntries(ctx, list, 50, 0)
	if !slices.ContainsFunc(es, func(x store.CollectionEntry) bool { return x.Information["Note"] == "boxed" }) {
		t.Error("the information in the collection is gone")
	}

	// IN-11: IGDB does not answer: nothing is added, and the next run tries again
	down = errors.New("429 Too Many Requests")
	before := owned()
	if _, err := s.Apply(ctx, it, []Progress{game("50", "Later")}); err == nil || !strings.Contains(err.Error(), "429") {
		t.Errorf("without IGDB = %v", err)
	}
	if owned() != before {
		t.Error("added without IGDB's answer")
	}
	down = nil
	apply("1 updated", game("50", "Later"))

	// a store whose works ikki cannot show: only what IGDB has
	// (and a game deleted once stays out, whatever the store)
	gog := func(n, title string) Progress { return Progress{Title: title, StoreIDs: map[string]string{"gog": n}} }
	apply("1 updated; not found: Unknown", gog("8", "Eschalon"), gog("620", "Portal 2"), gog("7", "Unknown"))
	s.FindGames = func(context.Context, string, []string, map[string]string) (map[string][]string, error) {
		return nil, ErrNoGameFinder
	}
	apply("1 updated", game("60", "No Key"))
}

// IN-12: an integration with news once a day is not asked every ten minutes.
func TestSeldom(t *testing.T) {
	s, it, ctx := newService(t)
	s.Store.DB.Exec(`INSERT INTO integration(id, user_id, lot, provider, settings) VALUES (?,?,'yank','x','{}')`, it.ID, it.UserID)
	log := func(ok bool, ago time.Duration) {
		s.Store.DB.Exec(`INSERT INTO integration_log(id, integration_id, ok, message, created_on) VALUES (?,?,?,'',?)`, db.NewID("ilg"), it.ID, ok, db.FormatTime(time.Now().Add(-ago)))
	}
	want := func(what string, due bool) {
		t.Helper()
		if got := s.due(ctx, it, 24*time.Hour); got != due {
			t.Errorf("%s: due = %v", what, got)
		}
	}
	want("never ran", true)
	log(false, 20*time.Minute)
	want("just failed", false)
	log(true, 23*time.Hour)
	want("ran today", false)
	s.Store.DB.Exec(`DELETE FROM integration_log`)
	log(true, 24*time.Hour)
	want("ran yesterday", true)
	log(false, 65*time.Minute)
	want("failed an hour ago", true)
	if !s.due(ctx, it, 0) {
		t.Error("one without an interval waits")
	}
}
