package myanimelist

import (
	"bytes"
	"compress/gzip"
	"context"
	"strings"
	"testing"
	"time"

	"github.com/rurutheGeek/ikki/internal/media"
)

const animeXML = `<?xml version="1.0" encoding="UTF-8"?>
<myanimelist>
  <myinfo>
    <user_id>1</user_id>
    <user_name>test</user_name>
  </myinfo>
  <anime>
      <series_animedb_id>21</series_animedb_id>
      <series_title>One Piece</series_title>
      <series_type>TV</series_type>
      <series_episodes>1000</series_episodes>
      <my_watched_episodes>2</my_watched_episodes>
      <my_start_date>2020-01-02</my_start_date>
      <my_finish_date>0000-00-00</my_finish_date>
      <my_score>8</my_score>
      <my_status>Watching</my_status>
    </anime>
    <anime>
      <series_animedb_id>1</series_animedb_id>
      <series_title>Cowboy Bebop</series_title>
      <series_episodes>26</series_episodes>
      <my_watched_episodes>0</my_watched_episodes>
      <my_start_date>0000-00-00</my_start_date>
      <my_finish_date>0000-00-00</my_finish_date>
      <my_score>0</my_score>
    </anime>
</myanimelist>`

const mangaXML = `<?xml version="1.0" encoding="UTF-8"?>
<myanimelist>
  <manga>
      <manga_mangadb_id>2</manga_mangadb_id>
      <manga_title>Berserk</manga_title>
      <manga_chapters>374</manga_chapters>
      <my_read_chapters>1</my_read_chapters>
      <my_start_date>2021-03-04</my_start_date>
      <my_finish_date>0000-00-00</my_finish_date>
      <my_score>10</my_score>
    </manga>
</myanimelist>`

func TestConvertAnimePlain(t *testing.T) {
	out, err := New().Convert(context.Background(), nil, strings.NewReader(animeXML))
	if err != nil {
		t.Fatal(err)
	}
	if len(out.Metadata) != 2 {
		t.Fatalf("metadata = %d", len(out.Metadata))
	}
	m := out.Metadata[0]
	if m.Lot != media.Anime || m.Source != media.MyAnimeList || m.Identifier != "21" || m.SourceID != "One Piece" {
		t.Fatalf("unexpected item: %+v", m)
	}
	if len(m.SeenHistory) != 2 {
		t.Fatalf("seen = %d", len(m.SeenHistory))
	}
	s := m.SeenHistory[1]
	if s.AnimeEpisodeNumber == nil || *s.AnimeEpisodeNumber != 2 {
		t.Fatalf("episode = %+v", s)
	}
	wantStart := time.Date(2020, 1, 2, 0, 0, 0, 0, time.UTC)
	if s.StartedOn == nil || !s.StartedOn.Equal(wantStart) || s.EndedOn != nil {
		t.Fatalf("dates = %+v / %+v", s.StartedOn, s.EndedOn)
	}
	if len(s.ProvidersConsumedOn) != 1 || s.ProvidersConsumedOn[0] != "myanimelist" {
		t.Fatalf("providers = %+v", s.ProvidersConsumedOn)
	}
	if m.Reviews[0].Rating == nil || *m.Reviews[0].Rating != 80 {
		t.Fatalf("rating = %+v", m.Reviews)
	}
	m2 := out.Metadata[1]
	if len(m2.SeenHistory) != 0 || m2.Reviews[0].Rating != nil {
		t.Fatalf("zero entry: %+v", m2)
	}
}

func TestConvertMangaGzip(t *testing.T) {
	var buf bytes.Buffer
	zw := gzip.NewWriter(&buf)
	if _, err := zw.Write([]byte(mangaXML)); err != nil {
		t.Fatal(err)
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	out, err := New().Convert(context.Background(), nil, bytes.NewReader(buf.Bytes()))
	if err != nil {
		t.Fatal(err)
	}
	if len(out.Metadata) != 1 {
		t.Fatalf("metadata = %d", len(out.Metadata))
	}
	m := out.Metadata[0]
	if m.Lot != media.Manga || m.Identifier != "2" || m.SourceID != "Berserk" {
		t.Fatalf("unexpected item: %+v", m)
	}
	if len(m.SeenHistory) != 1 {
		t.Fatalf("seen = %d", len(m.SeenHistory))
	}
	s := m.SeenHistory[0]
	if s.MangaChapterNumber == nil || *s.MangaChapterNumber != 1 {
		t.Fatalf("chapter = %+v", s)
	}
	if s.StartedOn == nil || !s.StartedOn.Equal(time.Date(2021, 3, 4, 0, 0, 0, 0, time.UTC)) || s.EndedOn != nil {
		t.Fatalf("dates = %+v", s)
	}
	if m.Reviews[0].Rating == nil || *m.Reviews[0].Rating != 100 {
		t.Fatalf("rating = %+v", m.Reviews)
	}
}
