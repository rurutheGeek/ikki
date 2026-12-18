package main

import (
	"context"
	"io"

	"github.com/rurutheGeek/ikki/internal/config"
	"github.com/rurutheGeek/ikki/internal/importers/anilist"
	"github.com/rurutheGeek/ikki/internal/importers/goodreads"
	"github.com/rurutheGeek/ikki/internal/importers/grouvee"
	"github.com/rurutheGeek/ikki/internal/importers/igdb"
	"github.com/rurutheGeek/ikki/internal/importers/imdb"
	"github.com/rurutheGeek/ikki/internal/importers/myanimelist"
	"github.com/rurutheGeek/ikki/internal/importers/storygraph"
	"github.com/rurutheGeek/ikki/internal/importers/trakt"
	"github.com/rurutheGeek/ikki/internal/transfer"
)

// allImporters lists the importers besides Ryot's JSON. Importers that need a
// server-side key are only offered when it is set.
func allImporters(p config.Providers) []transfer.Converter {
	cs := []transfer.Converter{anilist.New(), myanimelist.New(), igdb.New(), grouvee.New(), goodreads.New(), storygraph.New()}
	if p.TraktClientID != "" {
		cs = append(cs, withOpts{trakt.New(), map[string]string{"trakt_client_id": p.TraktClientID}})
	}
	if p.TMDBAccessToken != "" {
		cs = append(cs, withOpts{imdb.New(), map[string]string{"tmdb_access_token": p.TMDBAccessToken}})
	}
	return cs
}

// withOpts passes server-side settings to a converter.
type withOpts struct {
	transfer.Converter
	extra map[string]string
}

func (w withOpts) Convert(ctx context.Context, opts map[string]string, file io.Reader) (transfer.CompleteExport, error) {
	m := map[string]string{}
	for k, v := range opts {
		m[k] = v
	}
	for k, v := range w.extra {
		m[k] = v
	}
	return w.Converter.Convert(ctx, m, file)
}
