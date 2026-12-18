package integrations

import (
	"context"
	"crypto/md5"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/rurutheGeek/ikki/internal/media"
	"github.com/rurutheGeek/ikki/internal/providers/common"
)

// NavidromeYank records songs played on Navidrome (or another OpenSubsonic
// server that reports when songs were last played). Songs are matched to
// MusicBrainz recordings by the MusicBrainz id in their tags, or else by
// title and artist when FindRecording is set.
type NavidromeYank struct {
	FindRecording func(ctx context.Context, title, artist string, durationSec int) (string, error)
}

func NewNavidromeYank() *NavidromeYank { return &NavidromeYank{} }

func (NavidromeYank) Provider() string { return "navidrome" }

func (NavidromeYank) Fields() []Field {
	return []Field{
		{Name: "base_url", Label: "integration.field.base_url", Type: "url", Required: true},
		{Name: "username", Label: "integration.field.username", Type: "text", Required: true},
		{Name: "password", Label: "integration.field.password", Type: "password", Required: true},
	}
}

// at most this many title/artist lookups per run (MusicBrainz allows 1/s)
const maxLookups = 30

type subsonicSong struct {
	ID            string `json:"id"`
	Title         string `json:"title"`
	Artist        string `json:"artist"`
	Album         string `json:"album"`
	Duration      int    `json:"duration"`
	Played        string `json:"played"`
	MusicBrainzID string `json:"musicBrainzId"`
}

type subsonicAlbum struct {
	ID     string         `json:"id"`
	Name   string         `json:"name"`
	Played string         `json:"played"`
	Song   []subsonicSong `json:"song"`
}

type subsonicResponse struct {
	Response struct {
		Status string `json:"status"`
		Error  *struct {
			Code    int    `json:"code"`
			Message string `json:"message"`
		} `json:"error"`
		AlbumList2 struct {
			Album []subsonicAlbum `json:"album"`
		} `json:"albumList2"`
		Album subsonicAlbum `json:"album"`
	} `json:"subsonic-response"`
}

func subsonicCall(ctx context.Context, settings map[string]string, method string, params url.Values) (*subsonicResponse, error) {
	salt := make([]byte, 8)
	rand.Read(salt)
	s := hex.EncodeToString(salt)
	sum := md5.Sum([]byte(settings["password"] + s))
	params.Set("u", settings["username"])
	params.Set("t", hex.EncodeToString(sum[:]))
	params.Set("s", s)
	params.Set("v", "1.16.1")
	params.Set("c", "ikki")
	params.Set("f", "json")
	u := strings.TrimRight(strings.TrimSpace(settings["base_url"]), "/") + "/rest/" + method + "?" + params.Encode()
	var resp subsonicResponse
	if err := common.GetJSON(ctx, u, nil, &resp); err != nil {
		return nil, err
	}
	if resp.Response.Status != "ok" {
		if e := resp.Response.Error; e != nil {
			return nil, fmt.Errorf("navidrome: %s (%d)", e.Message, e.Code)
		}
		return nil, fmt.Errorf("navidrome: status %q", resp.Response.Status)
	}
	return &resp, nil
}

func subsonicTime(s string) time.Time {
	t, _ := time.Parse(time.RFC3339Nano, s)
	return t
}

func (n NavidromeYank) Fetch(ctx context.Context, settings map[string]string) ([]Progress, error) {
	since := time.Now().Add(-30 * 24 * time.Hour) // first run: the last month
	if v := settings["_since"]; v != "" {
		if t, err := time.Parse(time.RFC3339, v); err == nil {
			since = t.Add(-10 * time.Minute)
		}
	}
	var out []Progress
	lookups := 0
	for offset := 0; offset < 1000; offset += 100 {
		list, err := subsonicCall(ctx, settings, "getAlbumList2", url.Values{"type": {"recent"}, "size": {"100"}, "offset": {strconv.Itoa(offset)}})
		if err != nil {
			return nil, err
		}
		albums := list.Response.AlbumList2.Album
		older := false
		for _, a := range albums {
			if played := subsonicTime(a.Played); !played.IsZero() && played.Before(since) {
				older = true // sorted by last play: the rest is older
				break
			}
			full, err := subsonicCall(ctx, settings, "getAlbum", url.Values{"id": {a.ID}})
			if err != nil {
				return nil, err
			}
			for _, song := range full.Response.Album.Song {
				played := subsonicTime(song.Played)
				if played.IsZero() || played.Before(since) {
					continue
				}
				id := song.MusicBrainzID
				if id == "" && n.FindRecording != nil && lookups < maxLookups {
					lookups++
					id, _ = n.FindRecording(ctx, song.Title, song.Artist, song.Duration)
				}
				p := Progress{Lot: media.Music, Source: media.MusicBrainz, Identifier: id,
					Title: song.Title + " / " + song.Artist, Progress: 100, WatchedOn: "Navidrome"}
				if id == "" {
					p.Identifier, p.Unmatched = "", true
				}
				out = append(out, p)
			}
		}
		if older || len(albums) < 100 {
			break
		}
	}
	return out, nil
}
