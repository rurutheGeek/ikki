package main

import (
	"context"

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

// showFinder looks up a show from its episode's IDs on TMDb, when TMDb is set up.
func showFinder(reg *media.Registry) func(context.Context, map[string]string, string) (string, error) {
	if p, ok := reg.Get(media.TMDB); ok {
		if t, ok := p.(*tmdb.Provider); ok {
			return t.FindShow
		}
	}
	return nil
}
