// Package notify sends notifications to Discord, ntfy, Gotify, Apprise,
// Pushbullet, Pushover, Pushsafer, Telegram and email (Ryot's platforms).
package notify

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/rurutheGeek/ikki/internal/providers/common"
)

// Service addresses (variables so tests can point them at a fake server).
var (
	pushbulletURL = "https://api.pushbullet.com/v2/pushes"
	pushoverURL   = "https://api.pushover.net/1/messages.json"
	pushsaferURL  = "https://www.pushsafer.com/api"
	telegramURL   = "https://api.telegram.org"
)

// sendTimeout bounds one message (a variable for tests).
var sendTimeout = 20 * time.Second

// Platforms lists supported platforms and their settings fields.
var Platforms = []Platform{
	{"discord", []string{"url"}},
	{"ntfy", []string{"url", "topic", "priority", "auth_header"}},
	{"gotify", []string{"url", "token", "priority"}},
	{"apprise", []string{"url", "key"}},
	{"pushbullet", []string{"api_token"}},
	{"pushover", []string{"key", "app_key"}},
	{"pushsafer", []string{"key"}},
	{"telegram", []string{"bot_token", "chat_id"}},
	{"email", []string{"smtp_server", "smtp_port", "smtp_user", "smtp_password", "from", "to"}},
}

type Platform struct {
	Lot    string
	Fields []string
}

// Added is a platform of a plugin.
type Added struct {
	Lot    string
	Fields []Field
	Send   func(ctx context.Context, settings map[string]string, title, msg string) error
}

// Field is a setting of a platform.
type Field struct {
	Name     string
	Label    string // i18n key
	Type     string // of the input
	Required bool
}

// secrets are the fields shown as passwords.
var secrets = []string{"smtp_password", "token", "bot_token", "api_token"}

func (p Platform) added() Added {
	a := Added{Lot: p.Lot, Send: func(ctx context.Context, s map[string]string, title, msg string) error {
		return Send(ctx, p.Lot, s, title, msg)
	}}
	for _, f := range p.Fields {
		t := "text"
		if slices.Contains(secrets, f) {
			t = "password"
		}
		a.Fields = append(a.Fields, Field{Name: f, Label: "notify.field." + f, Type: t})
	}
	return a
}

// Send delivers a message. Settings come from the notification_platform row.
func Send(ctx context.Context, lot string, s map[string]string, title, msg string) error {
	ctx, cancel := context.WithTimeout(ctx, sendTimeout)
	defer cancel()
	full := title + "\n" + msg
	switch lot {
	case "discord":
		return common.Do(ctx, http.MethodPost, s["url"], nil, map[string]any{"content": full}, nil)
	case "ntfy":
		base := strings.TrimRight(or(s["url"], "https://ntfy.sh"), "/")
		h := map[string]string{"Title": title}
		if p := s["priority"]; p != "" {
			h["Priority"] = p
		}
		if a := s["auth_header"]; a != "" {
			h["Authorization"] = a
		}
		return common.Do(ctx, http.MethodPost, base+"/"+url.PathEscape(s["topic"]), h, msg, nil)
	case "gotify":
		pr := 5
		fmt.Sscan(s["priority"], &pr)
		u := strings.TrimRight(s["url"], "/") + "/message?token=" + url.QueryEscape(s["token"])
		return common.Do(ctx, http.MethodPost, u, nil, map[string]any{"title": title, "message": msg, "priority": pr}, nil)
	case "apprise":
		u := strings.TrimRight(s["url"], "/") + "/notify/" + url.PathEscape(s["key"])
		return common.Do(ctx, http.MethodPost, u, nil, map[string]any{"title": title, "body": msg}, nil)
	case "pushbullet":
		return common.Do(ctx, http.MethodPost, pushbulletURL, map[string]string{"Access-Token": s["api_token"]},
			map[string]any{"type": "note", "title": title, "body": msg}, nil)
	case "pushover":
		return common.Do(ctx, http.MethodPost, pushoverURL, nil,
			map[string]any{"token": or(s["app_key"], ""), "user": s["key"], "title": title, "message": msg}, nil)
	case "pushsafer":
		form := url.Values{"k": {s["key"]}, "t": {title}, "m": {msg}}
		return common.Do(ctx, http.MethodPost, pushsaferURL, map[string]string{"Content-Type": "application/x-www-form-urlencoded"}, form.Encode(), nil)
	case "telegram":
		u := telegramURL + "/bot" + s["bot_token"] + "/sendMessage"
		return common.Do(ctx, http.MethodPost, u, nil, map[string]any{"chat_id": s["chat_id"], "text": full}, nil)
	case "email":
		return sendMail(ctx, s, title, msg)
	}
	return fmt.Errorf("unknown platform %q", lot)
}

func or(a, b string) string {
	if a != "" {
		return a
	}
	return b
}
