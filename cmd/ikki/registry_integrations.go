package main

import (
	"github.com/rurutheGeek/ikki/internal/integrations"
	"github.com/rurutheGeek/ikki/internal/media"
	"github.com/rurutheGeek/ikki/internal/providers/musicbrainz"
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
