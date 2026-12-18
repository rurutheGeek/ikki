// Package myanimelist imports MyAnimeList anime and manga XML exports.
package myanimelist

import (
	"bufio"
	"compress/gzip"
	"context"
	"encoding/xml"
	"fmt"
	"io"
	"strconv"
	"strings"
	"time"

	"github.com/rurutheGeek/ikki/internal/media"
	"github.com/rurutheGeek/ikki/internal/transfer"
)

type Importer struct{}

func New() *Importer { return &Importer{} }

func (*Importer) Name() string { return "myanimelist" }

func (*Importer) Fields() []transfer.Field {
	return []transfer.Field{{Name: "file", Label: "import.field.file", Type: "file", Required: true}}
}

type malEntry struct {
	SeriesAnimeDBID   string `xml:"series_animedb_id"`
	SeriesTitle       string `xml:"series_title"`
	SeriesEpisodes    string `xml:"series_episodes"`
	MyWatchedEpisodes string `xml:"my_watched_episodes"`
	MangaMangaDBID    string `xml:"manga_mangadb_id"`
	MangaTitle        string `xml:"manga_title"`
	MangaChapters     string `xml:"manga_chapters"`
	MyReadChapters    string `xml:"my_read_chapters"`
	MyStartDate       string `xml:"my_start_date"`
	MyFinishDate      string `xml:"my_finish_date"`
	MyScore           string `xml:"my_score"`
}

type malItem struct {
	identifier string
	title      string
	done       int
	start      string
	finish     string
	score      int
}

func parseDate(s string) *time.Time {
	s = strings.TrimSpace(s)
	if s == "" || strings.HasPrefix(s, "0000") {
		return nil
	}
	t, err := time.Parse("2006-01-02", s)
	if err != nil {
		return nil
	}
	t = t.UTC()
	return &t
}

// parseXML reads MAL's export: <myanimelist> with one <anime> or <manga>
// element per entry.
func parseXML(r io.Reader) (anime []malItem, manga []malItem, err error) {
	dec := xml.NewDecoder(r)
	for {
		tok, derr := dec.Token()
		if derr == io.EOF {
			break
		}
		if derr != nil {
			return nil, nil, derr
		}
		se, ok := tok.(xml.StartElement)
		if !ok || (se.Name.Local != "anime" && se.Name.Local != "manga") {
			continue
		}
		var e malEntry
		if err := dec.DecodeElement(&e, &se); err != nil {
			return nil, nil, err
		}
		if se.Name.Local == "anime" {
			if mi, ok := convertEntry(e, media.Anime); ok {
				anime = append(anime, mi)
			}
		} else if mi, ok := convertEntry(e, media.Manga); ok {
			manga = append(manga, mi)
		}
	}
	return anime, manga, nil
}

func parseInt(s string) int {
	v, err := strconv.Atoi(strings.TrimSpace(s))
	if err != nil {
		return 0
	}
	return v
}

func convertEntry(e malEntry, lot media.Lot) (malItem, bool) {
	var id, title, doneRaw, scoreRaw string
	if lot == media.Anime {
		id, title, doneRaw, scoreRaw = e.SeriesAnimeDBID, e.SeriesTitle, e.MyWatchedEpisodes, e.MyScore
	} else {
		id, title, doneRaw, scoreRaw = e.MangaMangaDBID, e.MangaTitle, e.MyReadChapters, e.MyScore
	}
	id = strings.TrimSpace(id)
	if _, err := strconv.ParseUint(id, 10, 64); err != nil {
		return malItem{}, false
	}
	done := parseInt(doneRaw)
	if done < 0 {
		done = 0
	}
	return malItem{
		identifier: id,
		title:      title,
		done:       done,
		start:      e.MyStartDate,
		finish:     e.MyFinishDate,
		score:      parseInt(scoreRaw),
	}, true
}

func convertToFormat(item malItem, lot media.Lot) transfer.MetadataItem {
	mi := transfer.MetadataItem{
		Lot:         lot,
		SourceID:    item.title,
		Identifier:  item.identifier,
		Source:      media.MyAnimeList,
		Reviews:     []transfer.Rating{},
		Collections: []transfer.CollectionEntity{},
		SeenHistory: []transfer.Seen{},
	}
	for num := 1; num <= item.done; num++ {
		seen := transfer.Seen{
			StartedOn:           parseDate(item.start),
			EndedOn:             parseDate(item.finish),
			ProvidersConsumedOn: []string{"myanimelist"},
		}
		if lot == media.Anime {
			n := num
			seen.AnimeEpisodeNumber = &n
		} else {
			c := float64(num)
			seen.MangaChapterNumber = &c
		}
		mi.SeenHistory = append(mi.SeenHistory, seen)
	}
	review := transfer.Rating{}
	if item.score != 0 {
		r := float64(item.score) * 10
		review.Rating = &r
	}
	mi.Reviews = append(mi.Reviews, review)
	return mi
}

func (i *Importer) Convert(ctx context.Context, _ map[string]string, file io.Reader) (transfer.CompleteExport, error) {
	var out transfer.CompleteExport
	if file == nil {
		return out, fmt.Errorf("no file")
	}
	br := bufio.NewReader(file)
	var rd io.Reader = br
	if magic, err := br.Peek(2); err == nil && len(magic) == 2 && magic[0] == 0x1f && magic[1] == 0x8b {
		gz, err := gzip.NewReader(br)
		if err != nil {
			return out, err
		}
		defer gz.Close()
		rd = gz
	}
	anime, manga, err := parseXML(rd)
	if err != nil {
		return out, err
	}
	for _, item := range anime {
		out.Metadata = append(out.Metadata, convertToFormat(item, media.Anime))
	}
	for _, item := range manga {
		out.Metadata = append(out.Metadata, convertToFormat(item, media.Manga))
	}
	return out, nil
}
