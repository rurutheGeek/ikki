// Package imdb imports IMDb ratings and watchlist CSV exports.
package imdb

import (
	"context"
	"encoding/csv"
	"fmt"
	"io"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/rurutheGeek/ikki/internal/media"
	"github.com/rurutheGeek/ikki/internal/providers/common"
	"github.com/rurutheGeek/ikki/internal/transfer"
)

type Importer struct{}

func New() *Importer { return &Importer{} }

func (*Importer) Name() string { return "imdb" }

func (*Importer) Fields() []transfer.Field {
	return []transfer.Field{{Name: "file", Label: "import.field.file", Type: "file", Required: true}}
}

// tmdbAPIBase is swapped out by tests.
var tmdbAPIBase = "https://api.themoviedb.org/3"

func findTMDB(ctx context.Context, token, imdbID string) (string, bool) {
	q := url.Values{}
	q.Set("external_source", "imdb_id")
	q.Set("language", "en-US")
	u := fmt.Sprintf("%s/find/%s?%s", tmdbAPIBase, url.PathEscape(imdbID), q.Encode())
	var rsp struct {
		MovieResults []struct {
			ID int64 `json:"id"`
		} `json:"movie_results"`
		TVResults []struct {
			ID int64 `json:"id"`
		} `json:"tv_results"`
	}
	if err := common.GetJSON(ctx, u, map[string]string{"Authorization": "Bearer " + token}, &rsp); err != nil {
		return "", false
	}
	if len(rsp.MovieResults) > 0 {
		return strconv.FormatInt(rsp.MovieResults[0].ID, 10), true
	}
	if len(rsp.TVResults) > 0 {
		return strconv.FormatInt(rsp.TVResults[0].ID, 10), true
	}
	return "", false
}

func (i *Importer) Convert(ctx context.Context, opts map[string]string, file io.Reader) (transfer.CompleteExport, error) {
	var out transfer.CompleteExport
	if file == nil {
		return out, fmt.Errorf("no file")
	}
	token := strings.TrimSpace(opts["tmdb_access_token"])
	if token == "" {
		return out, nil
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
	if _, ok := idx["const"]; !ok {
		return out, fmt.Errorf("imdb: csv missing Const column")
	}
	if _, ok := idx["title type"]; !ok {
		return out, fmt.Errorf("imdb: csv missing Title Type column")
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
		constID := strings.TrimSpace(get(rec, "const"))
		if constID == "" {
			continue
		}
		var lot media.Lot
		switch get(rec, "title type") {
		case "Movie", "Video", "movie", "video":
			lot = media.Movie
		case "TV Series", "TV Mini Series", "tvSeries", "tvMiniSeries":
			lot = media.Show
		default:
			continue
		}
		tmdbID, ok := findTMDB(ctx, token, constID)
		if !ok {
			continue
		}

		var rating *float64
		if raw := strings.TrimSpace(get(rec, "your rating")); raw != "" {
			v, err := strconv.ParseFloat(raw, 64)
			if err != nil || v < 1 || v > 10 {
				continue
			}
			rating = &v
		}
		var endedOn *time.Time
		if raw := strings.TrimSpace(get(rec, "date rated")); raw != "" {
			t, err := time.Parse("2006-01-02", raw)
			if err != nil {
				t, err = time.Parse("2006/01/02", raw)
			}
			if err != nil {
				continue
			}
			t = t.UTC()
			endedOn = &t
		}

		isWatched := rating != nil || endedOn != nil
		collections := []transfer.CollectionEntity{}
		seen := []transfer.Seen{}
		if isWatched {
			seen = append(seen, transfer.Seen{
				EndedOn:             endedOn,
				ProvidersConsumedOn: []string{"imdb"},
			})
		} else {
			collections = append(collections, transfer.CollectionEntity{CollectionName: "Watchlist"})
		}
		reviews := []transfer.Rating{}
		if rating != nil {
			v := *rating * 10
			reviews = append(reviews, transfer.Rating{Rating: &v})
		}
		out.Metadata = append(out.Metadata, transfer.MetadataItem{
			Lot:         lot,
			SourceID:    constID,
			Identifier:  tmdbID,
			Source:      media.TMDB,
			Reviews:     reviews,
			Collections: collections,
			SeenHistory: seen,
		})
	}
	return out, nil
}
