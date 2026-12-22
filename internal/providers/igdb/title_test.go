package igdb

import (
	"encoding/json"
	"testing"
)

func TestJapaneseTitle(t *testing.T) {
	for body, want := range map[string]string{
		`{"game_localizations":[{"name":"마법사","region":{"identifier":"ko-KR"}},{"name":"魔術師","region":{"identifier":"ja-JP"}}]}`:   "魔術師",
		`{"alternative_names":[{"name":"巫师","comment":"Chinese title"},{"name":"ウィッチャー","comment":""}]}`:                           "ウィッチャー",
		`{"alternative_names":[{"name":"龍","comment":"Japanese title"}]}`:                                                          "龍",
		`{"alternative_names":[{"name":"巫师","comment":"Chinese title"},{"name":"Ryu","comment":"Japanese title - romanization"}]}`: "",
	} {
		var g game
		if err := json.Unmarshal([]byte(body), &g); err != nil {
			t.Fatal(err)
		}
		if got := g.japaneseTitle(); got != want {
			t.Errorf("%s: got %q, want %q", body, got, want)
		}
	}
}
