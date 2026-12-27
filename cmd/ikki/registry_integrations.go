package main

import (
	"context"
	"slices"

	"github.com/rurutheGeek/ikki/internal/integrations"
	"github.com/rurutheGeek/ikki/internal/media"
	"github.com/rurutheGeek/ikki/internal/providers/musicbrainz"
	"github.com/rurutheGeek/ikki/internal/providers/tmdb"
)

// allIntegrations lists the integration implementations.
func allIntegrations(reg *media.Registry) []any {
	navidrome := integrations.NewNavidromeYank()
	if p, ok := reg.Get(media.MusicBrainz); ok {
		if mb, ok := p.(*musicbrainz.Provider); ok {
			navidrome.FindRecording = mb.FindRecording
		}
	}
	return []any{
		integrations.NewKavitaYank(), navidrome,
		integrations.NewJellyfinSink(), integrations.NewEmbySink(), integrations.NewPlexSink(),
		integrations.NewKodiSink(), integrations.NewGenericJSONSink(),
		integrations.NewRadarrPush(), integrations.NewSonarrPush(),
	}
}

// showFinder looks up a show from its episode's IDs on TMDb. TMDb may be set
// up or removed while the server runs, so it is looked up at each call.
func showFinder(reg *media.Registry) func(context.Context, map[string]string, string) (string, error) {
	return func(ctx context.Context, ids map[string]string, title string) (string, error) {
		if p, ok := reg.Get(media.TMDB); ok {
			if t, ok := p.(*tmdb.Provider); ok {
				return t.FindShow(ctx, ids, title)
			}
		}
		return "", integrations.ErrNoShowFinder
	}
}

// gameFinder looks up games on IGDB by their numbers in a store, else by their
// titles there. Like TMDb, IGDB may come and go while the server runs.
func gameFinder(reg *media.Registry) func(context.Context, string, []string, map[string]string) (map[string][]string, error) {
	return func(ctx context.Context, shop string, numbers []string, titles map[string]string) (map[string][]string, error) {
		if p, ok := reg.Get(media.IGDB); ok {
			if g, ok := p.(interface {
				FindByStore(context.Context, string, []string) (map[string][]string, error)
				FindByTitle(context.Context, string, []string) (map[string]string, error)
			}); ok {
				found, err := g.FindByStore(ctx, shop, numbers)
				if err != nil {
					return nil, err
				}
				var names []string
				for number, title := range titles {
					if len(found[number]) == 0 {
						names = append(names, title)
					}
				}
				slices.Sort(names)
				byTitle, err := g.FindByTitle(ctx, shop, slices.Compact(names))
				if err != nil {
					return nil, err
				}
				for number, title := range titles {
					if id := byTitle[title]; id != "" && len(found[number]) == 0 {
						found[number] = []string{id}
					}
				}
				return found, nil
			}
		}
		return nil, integrations.ErrNoGameFinder
	}
}
