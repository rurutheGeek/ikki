package transfer

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/rurutheGeek/ikki/internal/db"
	"github.com/rurutheGeek/ikki/internal/providers/common"
)

// What goes on is asked again after a week, what is finished is not.
func TestKeepAsksForWhatGoesOn(t *testing.T) {
	ctx := context.Background()
	j, _ := fillJobs(t, 0)
	add := func(id, lot, status, specifics string, checked any, library bool) {
		t.Helper()
		if _, err := j.Store.DB.Exec(`INSERT INTO metadata(id, lot, source, identifier, title, production_status, specifics, released_checked_on, is_partial)
			VALUES (?,?,'anilist',?,?,?,?,?,0)`, id, lot, id, id, status, specifics, checked); err != nil {
			t.Fatal(err)
		}
		if library {
			j.Store.DB.Exec(`INSERT INTO user_to_entity(user_id, entity_id, entity_lot) VALUES ('u1',?,'metadata'), ('u2',?,'metadata')`, id, id)
		}
	}
	old, recent := db.FormatTime(time.Now().Add(-8*24*time.Hour)), db.FormatTime(time.Now().Add(-24*time.Hour))
	add("a_new", "manga", "releasing", `{}`, nil, true)
	add("b_old", "anime", "RELEASING", `{"episodes":12}`, old, true)
	add("c_show", "show", "Returning Series", `{}`, old, true)
	add("d_uncounted", "manga", "finished", `{}`, nil, true)
	add("n_recent", "manga", "releasing", `{}`, recent, true)
	add("n_finished", "manga", "finished", `{"volumes":3}`, nil, true)
	add("n_uncountable", "manga", "finished", `{}`, old, true)
	add("n_film", "movie", "In Production", `{}`, nil, true)
	add("n_nobody", "manga", "releasing", `{}`, nil, false)
	var asked []string
	j.Released = func(ctx context.Context, id string) error {
		asked = append(asked, id)
		if id == "b_old" {
			panic("odd answer")
		}
		return j.Store.ReleasedChecked(ctx, id)
	}
	j.keepRound(ctx)
	if want := []string{"a_new", "d_uncounted", "b_old", "c_show"}; !slices.Equal(asked, want) {
		t.Fatalf("asked %v, want %v", asked, want)
	}
	asked = nil
	j.keepRound(ctx) // only the one that failed
	if !slices.Equal(asked, []string{"b_old"}) {
		t.Fatalf("asked again: %v", asked)
	}
	// a source that is down is left alone until the next round
	j.Store.DB.Exec(`UPDATE metadata SET released_checked_on = NULL`)
	asked = nil
	j.Released = func(_ context.Context, id string) error {
		asked = append(asked, id)
		return &common.StatusError{Code: 429}
	}
	j.keepRound(ctx)
	if len(asked) != 1 {
		t.Fatalf("a busy source was asked %d times", len(asked))
	}
	asked = nil
	j.Released = func(_ context.Context, id string) error {
		asked = append(asked, id)
		return errors.New("one is broken")
	}
	if j.keepRound(ctx); len(asked) < 4 {
		t.Fatalf("one broken work stopped the round: %v", asked)
	}
}
