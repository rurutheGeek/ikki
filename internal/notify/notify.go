// Package notify sends notifications to Discord, ntfy, Gotify, Apprise,
// Pushbullet, Pushover, Pushsafer, Telegram and email (Ryot's platforms).
package notify

import (
	"context"
	"fmt"
	"net/http"
	"net/smtp"
	"net/url"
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

func FieldsFor(lot string) []string {
	for _, p := range Platforms {
		if p.Lot == lot {
			return p.Fields
		}
	}
	return nil
}

// Send delivers a message. Settings come from the notification_platform row.
func Send(ctx context.Context, lot string, s map[string]string, title, msg string) error {
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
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
		return sendMail(s, title, msg)
	}
	return fmt.Errorf("unknown platform %q", lot)
}

func sendMail(s map[string]string, subject, body string) error {
	host := s["smtp_server"]
	port := or(s["smtp_port"], "587")
	var a smtp.Auth
	if s["smtp_user"] != "" {
		a = smtp.PlainAuth("", s["smtp_user"], s["smtp_password"], host)
	}
	from := or(s["from"], s["smtp_user"])
	msg := "From: " + from + "\r\nTo: " + s["to"] + "\r\nSubject: " + subject + "\r\nContent-Type: text/plain; charset=UTF-8\r\n\r\n" + body
	return smtp.SendMail(host+":"+port, a, from, strings.Split(s["to"], ","), []byte(msg))
}

func or(a, b string) string {
	if a != "" {
		return a
	}
	return b
}
