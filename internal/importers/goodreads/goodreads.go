// Package goodreads imports a Goodreads CSV library export.
package goodreads

import (
	"context"
	"encoding/csv"
	"fmt"
	"io"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/rurutheGeek/ikki/internal/media"
	"github.com/rurutheGeek/ikki/internal/providers/common"
	"github.com/rurutheGeek/ikki/internal/transfer"
)

type Importer struct{}

func New() *Importer { return &Importer{} }

func (*Importer) Name() string { return "goodreads" }

func (*Importer) Fields() []transfer.Field {
	return []transfer.Field{{Name: "file", Label: "import.field.file", Type: "file", Required: true}}
}

// Swapped out by tests so no network is used.
var (
	googleBooksURL = "https://www.googleapis.com/books/v1/volumes"
	openLibraryURL = "https://openlibrary.org"
)

func boolPtr(v bool) *bool { return &v }

func titleCase(s string) string {
	var words []string
	var cur []rune
	flush := func() {
		if len(cur) > 0 {
			words = append(words, string(cur))
			cur = nil
		}
	}
	for _, r := range s {
		if !unicode.IsLetter(r) && !unicode.IsDigit(r) {
			flush()
			continue
		}
		if len(cur) > 0 && unicode.IsUpper(r) && (unicode.IsLower(cur[len(cur)-1]) || unicode.IsDigit(cur[len(cur)-1])) {
			flush()
		}
		cur = append(cur, r)
	}
	flush()
	for i, w := range words {
		rs := []rune(strings.ToLower(w))
		if len(rs) > 0 {
			rs[0] = unicode.ToUpper(rs[0])
		}
		words[i] = string(rs)
	}
	return strings.Join(words, " ")
}

func googleBooksID(ctx context.Context, isbn string) (string, bool) {
	headers := map[string]string{}
	if key := strings.TrimSpace(os.Getenv("IKKI_GOOGLE_BOOKS_API_KEY")); key != "" {
		headers["x-goog-api-key"] = key
	}
	u := googleBooksURL + "?q=" + url.QueryEscape("isbn:"+isbn)
	var rsp struct {
		Items []struct {
			ID string `json:"id"`
		} `json:"items"`
	}
	if err := common.GetJSON(ctx, u, headers, &rsp); err != nil {
		return "", false
	}
	if len(rsp.Items) == 0 || rsp.Items[0].ID == "" {
		return "", false
	}
	return rsp.Items[0].ID, true
}

func openLibraryID(ctx context.Context, isbn string) (string, bool) {
	u := openLibraryURL + "/isbn/" + url.PathEscape(isbn) + ".json"
	var rsp struct {
		Key string `json:"key"`
	}
	if err := common.GetJSON(ctx, u, nil, &rsp); err != nil {
		return "", false
	}
	key := strings.TrimRight(strings.TrimSpace(rsp.Key), "/")
	if i := strings.LastIndex(key, "/"); i >= 0 {
		key = key[i+1:]
	}
	if key == "" {
		return "", false
	}
	return key, true
}

func identifierFromISBN(ctx context.Context, isbn string) (string, media.Source, bool) {
	if id, ok := googleBooksID(ctx, isbn); ok {
		return id, media.GoogleBooks, true
	}
	if id, ok := openLibraryID(ctx, isbn); ok {
		return id, media.OpenLibrary, true
	}
	return "", "", false
}

func parseGoodreadsDate(s string) (time.Time, bool) {
	yearFirst := strings.Split(s, "/")[0]
	if len(yearFirst) == 4 {
		for _, layout := range []string{"2006/01/02", "2006/1/2"} {
			if t, err := time.Parse(layout, s); err == nil {
				return t.UTC(), true
			}
		}
		return time.Time{}, false
	}
	for _, layout := range []string{"1/2/06", "01/02/06"} {
		if t, err := time.Parse(layout, s); err == nil {
			return t.UTC(), true
		}
	}
	return time.Time{}, false
}

func (i *Importer) Convert(ctx context.Context, _ map[string]string, file io.Reader) (transfer.CompleteExport, error) {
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
	idx := map[string]int{}
	for i, h := range headers {
		idx[strings.ToLower(strings.TrimSpace(h))] = i
	}
	for _, key := range []string{"title", "isbn13", "my rating", "date read", "bookshelves", "my review", "read count"} {
		if _, ok := idx[key]; !ok {
			return out, fmt.Errorf("goodreads: csv missing %s column", key)
		}
	}
	get := func(rec []string, key string) string {
		i, ok := idx[key]
		if !ok || i >= len(rec) {
			return ""
		}
		return rec[i]
	}

	for {
		rec, err := r.Read()
		if err == io.EOF {
			break
		}
		if err != nil {
			return out, err
		}
		title := get(rec, "title")
		isbnRaw := get(rec, "isbn13")
		isbn := strings.TrimSpace(isbnRaw)
		isbn = strings.TrimLeft(isbn, "=")
		isbn = strings.Trim(isbn, "\"")
		if isbn == "" {
			continue
		}
		valid := true
		for _, c := range isbn {
			if c < '0' || c > '9' {
				valid = false
				break
			}
		}
		if !valid {
			continue
		}

		var rating *float64
		if raw := strings.TrimSpace(get(rec, "my rating")); raw != "" {
			v, err := strconv.ParseFloat(raw, 64)
			if err != nil {
				continue
			}
			if v > 0 {
				r := v * 20 // 1-5 stars to 0-100 (Ryot uses ×10, which halves them)
				rating = &r
			}
		}

		var readCount int
		if raw := strings.TrimSpace(get(rec, "read count")); raw != "" {
			v, err := strconv.Atoi(raw)
			if err != nil || v < 0 {
				continue
			}
			readCount = v
		}

		identifier, source, ok := identifierFromISBN(ctx, isbn)
		if !ok {
			continue
		}

		var review *transfer.Review
		if text := get(rec, "my review"); text != "" {
			review = &transfer.Review{Text: &text, Spoiler: boolPtr(false)}
		}

		seen := make([]transfer.Seen, 0, readCount)
		for n := 0; n < readCount; n++ {
			seen = append(seen, transfer.Seen{ProvidersConsumedOn: []string{"goodreads"}})
		}
		if readCount > 0 {
			if raw := get(rec, "date read"); raw != "" {
				if t, ok := parseGoodreadsDate(raw); ok {
					seen[0].EndedOn = &t
				}
			}
		}

		collections := []transfer.CollectionEntity{}
		if shelf := get(rec, "bookshelves"); shelf != "" {
			name := ""
			switch shelf {
			case "to-read":
				name = "Watchlist"
			case "currently-reading":
				name = "In Progress"
			default:
				name = titleCase(shelf)
			}
			collections = append(collections, transfer.CollectionEntity{CollectionName: name})
		}

		out.Metadata = append(out.Metadata, transfer.MetadataItem{
			Lot:         media.Book,
			SourceID:    title,
			Identifier:  identifier,
			Source:      source,
			Reviews:     []transfer.Rating{{Rating: rating, Review: review}},
			Collections: collections,
			SeenHistory: seen,
		})
	}
	return out, nil
}
