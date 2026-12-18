package goodreads

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/rurutheGeek/ikki/internal/media"
)

const sampleCSV = `Book Id,Title,Author,Author l-f,Additional Authors,ISBN,ISBN13,My Rating,Publisher,Binding,Number of Pages,Year Published,Original Publication Year,Date Read,Date Added,Bookshelves,Bookshelves with positions,Exclusive Shelf,My Review,Spoiler,Private Notes,Read Count,Owned Copies
53503544,The Big Sleep (Philip Marlowe #1),Raymond Chandler,"Chandler, Raymond",,"=""0140179766""","=""9780140179760""",5,Penguin,Paperback,231,1939,1939,2022/04/10,2022/04/11,read,read (#1),read,"A classic noir.",No,,1,0
22698053,A Man Called Ove,Fredrik Backman,"Backman, Fredrik",Henning Koch,"=""1494720323""","=""9781494720324""",0,Atria Books,Paperback,337,2014,2012,,2022/02/21,to-read,to-read (#7),to-read,,,,0,0
50202953,Piranesi,Susanna Clarke,"Clarke, Susanna",,"=""1526622393""","=""9781526622396""",4.5,Bloomsbury Publishing,Paperback,272,2020,2020,,2020/10/01,currently-reading,currently-reading (#2),currently-reading,,No,,1,1
999,Missing ISBN,Some Author,"Author, Some",,"=""abc123""","=""abc123""",0,Penguin,Paperback,100,2000,2000,,2020/01/01,to-read,,to-read,,,,0,0
54493401,Project Hail Mary,Andy Weir,"Weir, Andy",,"=""0593135197""","=""9780593135204""",4.0,Del Rey,Hardcover,496,2021,2021,2023/01/15,2022/12/01,my favorites,"my favorites (#3)",my favorites,"Loved it, really.",No,,1,0
60000001,Unknown Book,Unknown Author,"Author, Unknown",,"=""0000000000""","=""9780000000002""",0,,Paperback,100,2020,2020,,2020/01/01,read,,read,,,,1,0`

func TestConvert(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/books/v1/volumes":
			switch r.URL.Query().Get("q") {
			case "isbn:9780140179760":
				_, _ = w.Write([]byte(`{"totalItems":1,"items":[{"id":"gb-big-sleep","volumeInfo":{"title":"The Big Sleep"}}]}`))
			case "isbn:9781494720324":
				_, _ = w.Write([]byte(`{"totalItems":0}`))
			case "isbn:9781526622396":
				_, _ = w.Write([]byte(`{"totalItems":1,"items":[{"id":"gb-piranesi","volumeInfo":{"title":"Piranesi"}}]}`))
			case "isbn:9780593135204":
				_, _ = w.Write([]byte(`{"totalItems":1,"items":[{"id":"gb-project-hail-mary","volumeInfo":{"title":"Project Hail Mary"}}]}`))
			case "isbn:9780000000002":
				_, _ = w.Write([]byte(`{"totalItems":0}`))
			default:
				t.Errorf("unexpected google books query %q", r.URL.Query().Get("q"))
				http.Error(w, "unexpected", http.StatusInternalServerError)
			}
		case "/isbn/9781494720324.json":
			_, _ = w.Write([]byte(`{"key":"/works/OL17267881W","title":"A Man Called Ove"}`))
		case "/isbn/9780000000002.json":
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
	if imp.Name() != "goodreads" {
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
	if m.Lot != media.Book || m.Source != media.GoogleBooks || m.Identifier != "gb-big-sleep" || m.SourceID != "The Big Sleep (Philip Marlowe #1)" {
		t.Fatalf("first item = %+v", m)
	}
	if len(m.Collections) != 1 || m.Collections[0].CollectionName != "Read" {
		t.Fatalf("first collections = %+v", m.Collections)
	}
	if len(m.SeenHistory) != 1 {
		t.Fatalf("first seen = %+v", m.SeenHistory)
	}
	if m.SeenHistory[0].EndedOn == nil || !m.SeenHistory[0].EndedOn.Equal(time.Date(2022, 4, 10, 0, 0, 0, 0, time.UTC)) {
		t.Fatalf("first ended = %v", m.SeenHistory[0].EndedOn)
	}
	if len(m.SeenHistory[0].ProvidersConsumedOn) != 1 || m.SeenHistory[0].ProvidersConsumedOn[0] != "goodreads" {
		t.Fatalf("first providers = %+v", m.SeenHistory[0].ProvidersConsumedOn)
	}
	if len(m.Reviews) != 1 || m.Reviews[0].Rating == nil || *m.Reviews[0].Rating != 100 {
		t.Fatalf("first reviews = %+v", m.Reviews)
	}
	if m.Reviews[0].Review == nil || m.Reviews[0].Review.Text == nil || *m.Reviews[0].Review.Text != "A classic noir." ||
		m.Reviews[0].Review.Spoiler == nil || *m.Reviews[0].Review.Spoiler {
		t.Fatalf("first review = %+v", m.Reviews[0].Review)
	}

	m = out.Metadata[1]
	if m.Source != media.OpenLibrary || m.Identifier != "OL17267881W" || m.SourceID != "A Man Called Ove" {
		t.Fatalf("second item = %+v", m)
	}
	if len(m.Collections) != 1 || m.Collections[0].CollectionName != "Watchlist" {
		t.Fatalf("second collections = %+v", m.Collections)
	}
	if len(m.SeenHistory) != 0 {
		t.Fatalf("second seen = %+v", m.SeenHistory)
	}
	if len(m.Reviews) != 1 || m.Reviews[0].Rating != nil || m.Reviews[0].Review != nil {
		t.Fatalf("second reviews = %+v", m.Reviews)
	}

	m = out.Metadata[2]
	if m.Source != media.GoogleBooks || m.Identifier != "gb-piranesi" {
		t.Fatalf("third item = %+v", m)
	}
	if len(m.Collections) != 1 || m.Collections[0].CollectionName != "In Progress" {
		t.Fatalf("third collections = %+v", m.Collections)
	}
	if len(m.SeenHistory) != 1 || m.SeenHistory[0].EndedOn != nil {
		t.Fatalf("third seen = %+v", m.SeenHistory)
	}
	if len(m.Reviews) != 1 || m.Reviews[0].Rating == nil || *m.Reviews[0].Rating != 90 {
		t.Fatalf("third reviews = %+v", m.Reviews)
	}

	m = out.Metadata[3]
	if m.Source != media.GoogleBooks || m.Identifier != "gb-project-hail-mary" {
		t.Fatalf("fourth item = %+v", m)
	}
	if len(m.Collections) != 1 || m.Collections[0].CollectionName != "My Favorites" {
		t.Fatalf("fourth collections = %+v", m.Collections)
	}
	if m.Reviews[0].Rating == nil || *m.Reviews[0].Rating != 80 ||
		m.Reviews[0].Review == nil || m.Reviews[0].Review.Text == nil || *m.Reviews[0].Review.Text != "Loved it, really." {
		t.Fatalf("fourth reviews = %+v", m.Reviews)
	}
}
