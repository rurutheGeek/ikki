// Package igdb imports an IGDB list CSV export.
package igdb

import (
	"context"
	"encoding/csv"
	"fmt"
	"io"
	"strings"

	"github.com/rurutheGeek/ikki/internal/media"
	"github.com/rurutheGeek/ikki/internal/transfer"
)

type Importer struct{}

func New() *Importer { return &Importer{} }

func (*Importer) Name() string { return "igdb" }

func (*Importer) Fields() []transfer.Field {
	return []transfer.Field{
		{Name: "file", Label: "import.field.file", Type: "file", Required: true},
		{Name: "collection", Label: "import.field.collection", Type: "text", Required: true},
	}
}

func (i *Importer) Convert(ctx context.Context, opts map[string]string, file io.Reader) (transfer.CompleteExport, error) {
	var out transfer.CompleteExport
	if file == nil {
		return out, fmt.Errorf("no file")
	}
	r := csv.NewReader(file)
	r.FieldsPerRecord = -1
	headers, err := r.Read()
	if err == io.EOF {
		return out, nil
	}
	if err != nil {
		return out, err
	}
	if len(headers) > 0 {
		headers[0] = strings.TrimPrefix(headers[0], "\ufeff")
	}
	idIdx, gameIdx := -1, -1
	for idx, h := range headers {
		switch strings.ToLower(strings.TrimSpace(h)) {
		case "id":
			idIdx = idx
		case "game":
			gameIdx = idx
		}
	}
	if idIdx < 0 || gameIdx < 0 {
		return out, fmt.Errorf("igdb: csv must have id and game columns")
	}
	needed := idIdx
	if gameIdx > needed {
		needed = gameIdx
	}
	collection := opts["collection"]
	for {
		rec, err := r.Read()
		if err == io.EOF {
			break
		}
		if err != nil {
			return out, err
		}
		if len(rec) <= needed {
			continue
		}
		id := rec[idIdx]
		if id == "" {
			continue
		}
		game := rec[gameIdx]
		out.Metadata = append(out.Metadata, transfer.MetadataItem{
			Lot:        media.VideoGame,
			SourceID:   game,
			Identifier: id,
			Source:     media.IGDB,
			Reviews:    []transfer.Rating{},
			Collections: []transfer.CollectionEntity{
				{CollectionName: collection},
			},
			SeenHistory: []transfer.Seen{},
		})
	}
	return out, nil
}
