package anilist

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/rurutheGeek/ikki/internal/media"
)

type answer string

func (a answer) RoundTrip(r *http.Request) (*http.Response, error) {
	return &http.Response{StatusCode: 200, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(string(a))), Request: r}, nil
}

func TestWorksOfAPerson(t *testing.T) {
	old := media.HTTP.Transport
	defer func() { media.HTTP.Transport = old }()
	media.HTTP.Transport = answer(`{"data":{"Staff":{"name":{"full":"Tatsuya Endou"},"staffMedia":{"edges":[
		{"staffRole":"Original Creator","node":{"id":1,"type":"ANIME","status":"NOT_YET_RELEASED","countryOfOrigin":"JP","title":{"romaji":"SPY×FAMILY Season 4","native":"SPY×FAMILY 第4期"},"startDate":{"year":2027,"month":10}}},
		{"staffRole":"Story & Art","node":{"id":2,"type":"MANGA","status":"RELEASING","title":{"romaji":"SPY×FAMILY"},"startDate":{"year":2019,"month":3,"day":25}}},
		{"staffRole":"Endcard (ep 13)","node":{"id":3,"type":"ANIME","status":"NOT_YET_RELEASED","title":{"romaji":"Other"},"startDate":{}}},
		{"staffRole":"Assistant (former)","node":{"id":4,"type":"MANGA","status":"RELEASING","title":{"romaji":"Another"},"startDate":{"year":2026}}}]},
		"characterMedia":{"edges":[]}}}}`)
	d, err := New("romaji").PersonDetails(context.Background(), "staff:1")
	if err != nil || len(d.Works) != 4 {
		t.Fatal(err, d.Works)
	}
	for i, want := range []media.PersonWork{{Release: "2027-10", Upcoming: true}, {Release: "2019-03-25"}, {Upcoming: true, Minor: true}, {Release: "2026", Minor: true}} {
		if w := d.Works[i]; w.Release != want.Release || w.Upcoming != want.Upcoming || w.Minor != want.Minor {
			t.Errorf("%s: %+v", w.Role, w)
		}
	}
	if d.Works[0].Item.TitleJa != "SPY×FAMILY 第4期" {
		t.Errorf("title = %q", d.Works[0].Item.TitleJa)
	}
}
