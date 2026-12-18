package notify

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

type captured struct {
	Path, Query, Body string
	Header            http.Header
}

// NO-1: each platform gets the request shape its documentation asks for.
func TestSendShapes(t *testing.T) {
	var got captured
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		got = captured{r.URL.Path, r.URL.RawQuery, string(b), r.Header}
		if strings.Contains(r.URL.Path, "fail") {
			w.WriteHeader(401)
		}
	}))
	defer srv.Close()
	pushbulletURL, pushoverURL, pushsaferURL, telegramURL = srv.URL+"/pb", srv.URL+"/po", srv.URL+"/ps", srv.URL
	ctx := context.Background()
	jsonField := func(k string) any {
		var m map[string]any
		json.Unmarshal([]byte(got.Body), &m)
		return m[k]
	}
	cases := []struct {
		lot   string
		s     map[string]string
		check func() bool
	}{
		{"discord", map[string]string{"url": srv.URL + "/api/webhooks/1/x"}, func() bool {
			return got.Path == "/api/webhooks/1/x" && jsonField("content") == "T\nhello"
		}},
		{"ntfy", map[string]string{"url": srv.URL, "topic": "my topic", "priority": "4", "auth_header": "Bearer z"}, func() bool {
			return got.Path == "/my topic" && got.Body == "hello" &&
				got.Header.Get("Title") == "T" && got.Header.Get("Priority") == "4" && got.Header.Get("Authorization") == "Bearer z"
		}},
		{"gotify", map[string]string{"url": srv.URL + "/", "token": "a&b", "priority": "8"}, func() bool {
			return got.Path == "/message" && got.Query == "token=a%26b" && jsonField("priority") == float64(8) && jsonField("message") == "hello"
		}},
		{"apprise", map[string]string{"url": srv.URL, "key": "k1"}, func() bool {
			return got.Path == "/notify/k1" && jsonField("title") == "T" && jsonField("body") == "hello"
		}},
		{"pushbullet", map[string]string{"api_token": "pbt"}, func() bool {
			return got.Path == "/pb" && got.Header.Get("Access-Token") == "pbt" && jsonField("type") == "note"
		}},
		{"pushover", map[string]string{"key": "user1", "app_key": "app1"}, func() bool {
			return got.Path == "/po" && jsonField("user") == "user1" && jsonField("token") == "app1"
		}},
		{"pushsafer", map[string]string{"key": "psk"}, func() bool {
			return got.Path == "/ps" && got.Body == "k=psk&m=hello&t=T"
		}},
		{"telegram", map[string]string{"bot_token": "123:abc", "chat_id": "42"}, func() bool {
			return got.Path == "/bot123:abc/sendMessage" && jsonField("chat_id") == "42" && jsonField("text") == "T\nhello"
		}},
	}
	for _, tc := range cases {
		got = captured{}
		if err := Send(ctx, tc.lot, tc.s, "T", "hello"); err != nil {
			t.Errorf("%s: %v", tc.lot, err)
			continue
		}
		if !tc.check() {
			t.Errorf("%s sent %+v", tc.lot, got)
		}
	}
	// a failure names neither the Telegram token nor the gotify token
	err := Send(ctx, "telegram", map[string]string{"bot_token": "999:secret", "chat_id": "1"}, "T", "m")
	if err != nil {
		t.Fatalf("telegram to fake server: %v", err)
	}
	telegramURL = srv.URL + "/fail"
	if err := Send(ctx, "telegram", map[string]string{"bot_token": "999:secret"}, "T", "m"); err == nil || strings.Contains(err.Error(), "secret") {
		t.Errorf("telegram error = %v", err)
	}
	if err := Send(ctx, "gotify", map[string]string{"url": srv.URL + "/fail", "token": "gsecret"}, "T", "m"); err == nil || strings.Contains(err.Error(), "gsecret") {
		t.Errorf("gotify error = %v", err)
	}
	if Send(ctx, "nope", nil, "T", "m") == nil {
		t.Error("unknown platform accepted")
	}
}
