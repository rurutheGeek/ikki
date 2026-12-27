package integrations

import (
	"context"
	"errors"
	"fmt"

	"github.com/rurutheGeek/ikki/internal/media"
)

// ErrNoGameFinder is returned by FindGames when no source can answer now.
var ErrNoGameFinder = errors.New("no game finder")

// ownGames puts games of a store into the Owned collection of the
// integration's user. A game is looked up once: later runs skip it, also when
// the user has taken it out since.
func (s *Service) ownGames(ctx context.Context, it *Integration, shop string, games []Progress) (n int, unmatched, errs []string) {
	fail := func(err error) (int, []string, []string) { return n, unmatched, append(errs, err.Error()) }
	known, err := s.Store.StoreItems(ctx, it.UserID, shop)
	if err != nil {
		return fail(err)
	}
	var fresh []Progress
	var numbers []string
	titles := map[string]string{} // of games that nothing else identifies
	for _, g := range games {
		if id := g.StoreIDs[shop]; id != "" && !known[id] {
			known[id] = true
			fresh, numbers = append(fresh, g), append(numbers, id)
			if g.Identifier == "" && g.Title != "" {
				titles[id] = g.Title
			}
		}
	}
	if len(fresh) == 0 {
		return
	}
	found := map[string][]string{}
	if s.FindGames != nil {
		// Without an answer the games would come in from elsewhere and be there
		// twice, so the run fails and the next one tries again.
		if found, err = s.FindGames(ctx, shop, numbers, titles); err != nil && !errors.Is(err, ErrNoGameFinder) {
			return fail(fmt.Errorf("IGDB: %w", err))
		}
	}
	for i, g := range fresh {
		mid, err := s.game(ctx, it.UserID, g, found[numbers[i]])
		added := false
		if err == nil {
			added, err = s.Store.OwnFromStore(ctx, it.UserID, shop, numbers[i], mid)
		}
		switch {
		case errors.Is(err, errNoMatch):
			unmatched = append(unmatched, firstNonEmpty(g.Title, numbers[i]))
		case ctx.Err() != nil:
			return fail(ctx.Err())
		case err != nil:
			errs = append(errs, fmt.Sprintf("%s: %v", firstNonEmpty(g.Title, numbers[i]), err))
		case added:
			n++
		}
	}
	return
}

// game finds the work of a store's game: one the user has already, else the
// one on IGDB, else the store's own page as given by the integration.
func (s *Service) game(ctx context.Context, userID string, g Progress, igdb []string) (string, error) {
	const lot = media.VideoGame
	if g.Identifier != "" {
		if id, err := s.Store.PickWork(ctx, userID, g.Source, lot, []string{g.Identifier}); id != "" || err != nil {
			return id, err
		}
	}
	if len(igdb) > 0 {
		if id, err := s.Store.PickWork(ctx, userID, media.IGDB, lot, igdb); id != "" || err != nil {
			return id, err
		}
		return s.Store.EnsurePartial(ctx, media.SearchItem{Lot: lot, Source: media.IGDB, Identifier: igdb[0], Title: firstNonEmpty(g.Title, igdb[0])})
	}
	if id, err := s.Store.WorkByTitle(ctx, userID, lot, g.Title); id != "" || err != nil {
		return id, err
	}
	if g.Identifier == "" {
		return "", errNoMatch
	}
	return s.Store.EnsurePartial(ctx, media.SearchItem{Lot: lot, Source: g.Source, Identifier: g.Identifier, Title: firstNonEmpty(g.Title, g.Identifier)})
}
