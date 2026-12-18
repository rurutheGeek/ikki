package storygraph

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/rurutheGeek/ikki/internal/media"
)

const sampleCSV = `Title,Authors,Contributors,ISBN/UID,Format,Read Status,Date Added,Last Date Read,Dates Read,Read Count,Moods,Pace,Character- or Plot-Driven?,Strong Character Development?,Loveable Characters?,Diverse Characters?,Flawed Characters?,Star Rating,Review,Content Warnings,Content Warning Description,Tags,Owned?
The Glass Orchard,Mara Quill,,9781841950013,digital,read,2020/01/01,2021/03/10,2021/03/01-2021/03/10,1,reflective,medium,,,,,,4.5,Great read,,,,No
Northbound,Asha Kell,,9781841950020,audio,to-read,2020/01/01,,,0,,,,,,,,,,,,road trips,No
Quiet Engines,Liu Wen,,9781841950033,paperback,currently-reading,2020/01/01,,,0,,,,,,,,3.75,,,,,No
"A Book, With Comma",Ada Author,,9781841950044,paperback,did-not-finish,2020/01/01,2022/05/06,2022/05/01-2022/05/06,2,,,,,,,,0.0,"Loved it, really",,,"favorites, slow burn",No
No ISBN Book,Nobody Author,,,paperback,to-read,2020/01/01,,,0,,,,,,,,,,,,,No
UID Book,Someone,,B0NORTH001,audio,read,2020/01/01,,,0,,,,,,,,,,,,,No`

func TestConvert(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/books/v1/volumes":
			switch r.URL.Query().Get("q") {
			case "isbn:9781841950013":
				_, _ = w.Write([]byte(`{"totalItems":1,"items":[{"id":"sg-glass"}]}`))
			case "isbn:9781841950020":
				_, _ = w.Write([]byte(`{"totalItems":0}`))
			case "isbn:9781841950033":
				_, _ = w.Write([]byte(`{"totalItems":1,"items":[{"id":"sg-quiet"}]}`))
			case "isbn:9781841950044":
				_, _ = w.Write([]byte(`{"totalItems":1,"items":[{"id":"sg-comma"}]}`))
			case "isbn:B0NORTH001":
				_, _ = w.Write([]byte(`{"totalItems":0}`))
			default:
				t.Errorf("unexpected google books query %q", r.URL.Query().Get("q"))
				http.Error(w, "unexpected", http.StatusInternalServerError)
			}
		case "/isbn/9781841950020.json":
			_, _ = w.Write([]byte(`{"key":"/works/OL555W","title":"Northbound"}`))
		case "/isbn/B0NORTH001.json":
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte(`{"error":"notfound"}`))
		default:
			t.Errorf("unexpected request %s", r.URL.String())
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	oldGoogle, oldOpen := googleBooksURL, openLibraryURL
	googleBooksURL, openLibraryURL = srv.URL+"/books/v1/volumes", srv.URL
	defer func() {
		googleBooksURL, openLibraryURL = oldGoogle, oldOpen
	}()

	imp := New()
	if imp.Name() != "storygraph" {
		t.Fatalf("name = %q", imp.Name())
	}
	out, err := imp.Convert(context.Background(), nil, strings.NewReader(sampleCSV))
	if err != nil {
		t.Fatal(err)
	}
	if len(out.Metadata) != 4 {
		t.Fatalf("metadata = %d, want 4", len(out.Metadata))
	}

	m := out.Metadata[0]
	if m.Lot != media.Book || m.Source != media.GoogleBooks || m.Identifier != "sg-glass" || m.SourceID != "The Glass Orchard" {
		t.Fatalf("first item = %+v", m)
	}
	if len(m.Collections) != 1 || m.Collections[0].CollectionName != "Read" {
		t.Fatalf("first collections = %+v", m.Collections)
	}
	if len(m.SeenHistory) != 1 || m.SeenHistory[0].EndedOn == nil ||
		!m.SeenHistory[0].EndedOn.Equal(time.Date(2021, 3, 10, 0, 0, 0, 0, time.UTC)) {
		t.Fatalf("first seen = %+v", m.SeenHistory)
	}
	if len(m.SeenHistory[0].ProvidersConsumedOn) != 1 || m.SeenHistory[0].ProvidersConsumedOn[0] != "storygraph" {
		t.Fatalf("first providers = %+v", m.SeenHistory[0].ProvidersConsumedOn)
	}
	if len(m.Reviews) != 1 || m.Reviews[0].Rating == nil || *m.Reviews[0].Rating != 45 ||
		m.Reviews[0].Review == nil || m.Reviews[0].Review.Text == nil || *m.Reviews[0].Review.Text != "Great read" ||
		m.Reviews[0].Review.Spoiler == nil || *m.Reviews[0].Review.Spoiler {
		t.Fatalf("first reviews = %+v", m.Reviews)
	}

	m = out.Metadata[1]
	if m.Source != media.OpenLibrary || m.Identifier != "OL555W" || m.SourceID != "Northbound" {
		t.Fatalf("second item = %+v", m)
	}
	if len(m.Collections) != 2 || m.Collections[0].CollectionName != "Watchlist" || m.Collections[1].CollectionName != "Road Trips" {
		t.Fatalf("second collections = %+v", m.Collections)
	}
	if len(m.SeenHistory) != 0 {
		t.Fatalf("second seen = %+v", m.SeenHistory)
	}
	if len(m.Reviews) != 1 || m.Reviews[0].Rating != nil || m.Reviews[0].Review != nil {
		t.Fatalf("second reviews = %+v", m.Reviews)
	}

	m = out.Metadata[2]
	if m.Source != media.GoogleBooks || m.Identifier != "sg-quiet" {
		t.Fatalf("third item = %+v", m)
	}
	if len(m.Collections) != 1 || m.Collections[0].CollectionName != "In Progress" {
		t.Fatalf("third collections = %+v", m.Collections)
	}
	if len(m.SeenHistory) != 0 {
		t.Fatalf("third seen = %+v", m.SeenHistory)
	}
	if len(m.Reviews) != 1 || m.Reviews[0].Rating == nil || *m.Reviews[0].Rating != 37.5 {
		t.Fatalf("third reviews = %+v", m.Reviews)
	}

	m = out.Metadata[3]
	if m.Source != media.GoogleBooks || m.Identifier != "sg-comma" || m.SourceID != "A Book, With Comma" {
		t.Fatalf("fourth item = %+v", m)
	}
	if len(m.Collections) != 3 || m.Collections[0].CollectionName != "Did Not Finish" ||
		m.Collections[1].CollectionName != "Favorites" || m.Collections[2].CollectionName != "Slow Burn" {
		t.Fatalf("fourth collections = %+v", m.Collections)
	}
	if len(m.SeenHistory) != 2 {
		t.Fatalf("fourth seen = %+v", m.SeenHistory)
	}
	if m.SeenHistory[0].EndedOn == nil || !m.SeenHistory[0].EndedOn.Equal(time.Date(2022, 5, 6, 0, 0, 0, 0, time.UTC)) ||
		m.SeenHistory[1].EndedOn != nil {
		t.Fatalf("fourth seen dates = %+v", m.SeenHistory)
	}
	if m.Reviews[0].Rating == nil || *m.Reviews[0].Rating != 0 ||
		m.Reviews[0].Review == nil || m.Reviews[0].Review.Text == nil || *m.Reviews[0].Review.Text != "Loved it, really" {
		t.Fatalf("fourth reviews = %+v", m.Reviews)
	}
}
