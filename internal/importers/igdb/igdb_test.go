package igdb

import (
	"context"
	"strings"
	"testing"

	"github.com/rurutheGeek/ikki/internal/media"
)

func TestConvert(t *testing.T) {
	csvData := "id,game\n" +
		"1234,The Legend of Zelda: Breath of the Wild\n" +
		"5678,Hades\n" +
		",Missing Id\n"
	imp := New()
	if imp.Name() != "igdb" {
		t.Fatalf("name = %q", imp.Name())
	}
	out, err := imp.Convert(context.Background(), map[string]string{"collection": "Favorites"}, strings.NewReader(csvData))
	if err != nil {
		t.Fatal(err)
	}
	if len(out.Metadata) != 2 {
		t.Fatalf("metadata = %d", len(out.Metadata))
	}
	m := out.Metadata[0]
	if m.Lot != media.VideoGame || m.Source != media.IGDB || m.Identifier != "1234" || m.SourceID != "The Legend of Zelda: Breath of the Wild" {
		t.Fatalf("unexpected item: %+v", m)
	}
	if len(m.Collections) != 1 || m.Collections[0].CollectionName != "Favorites" {
		t.Fatalf("collections = %+v", m.Collections)
	}
	if out.Metadata[1].Identifier != "5678" || out.Metadata[1].SourceID != "Hades" {
		t.Fatalf("second item = %+v", out.Metadata[1])
	}
}
