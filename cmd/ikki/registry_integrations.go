package main

import "github.com/rurutheGeek/ikki/internal/integrations"

// allIntegrations lists the integration implementations.
func allIntegrations() []any {
	return []any{
		integrations.NewJellyfinSink(), integrations.NewEmbySink(), integrations.NewPlexSink(),
		integrations.NewKodiSink(), integrations.NewGenericJSONSink(),
	}
}
