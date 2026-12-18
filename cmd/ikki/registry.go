package main

import (
	"github.com/rurutheGeek/ikki/internal/importers/anilist"
	"github.com/rurutheGeek/ikki/internal/importers/grouvee"
	"github.com/rurutheGeek/ikki/internal/importers/igdb"
	"github.com/rurutheGeek/ikki/internal/importers/myanimelist"
	"github.com/rurutheGeek/ikki/internal/transfer"
)

// allImporters lists the importers besides Ryot's JSON.
func allImporters() []transfer.Converter {
	return []transfer.Converter{anilist.New(), myanimelist.New(), igdb.New(), grouvee.New()}
}

// allIntegrations lists the integration implementations.
func allIntegrations() []any {
	return []any{}
}
