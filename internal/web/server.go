// Package web serves the HTML interface and the JSON API.
package web

import (
	"context"
	"embed"
	"errors"
	"fmt"
	"html/template"
	"io/fs"
	"log/slog"
	"math"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/rurutheGeek/ikki/internal/auth"
	"github.com/rurutheGeek/ikki/internal/config"
	"github.com/rurutheGeek/ikki/internal/i18n"
	"github.com/rurutheGeek/ikki/internal/integrations"
	"github.com/rurutheGeek/ikki/internal/media"
	"github.com/rurutheGeek/ikki/internal/notify"
	"github.com/rurutheGeek/ikki/internal/plugins"
	"github.com/rurutheGeek/ikki/internal/store"
	"github.com/rurutheGeek/ikki/internal/transfer"
	"github.com/rurutheGeek/ikki/internal/translate"
)

//go:embed templates/*.html
var templateFS embed.FS

//go:embed static
var staticFS embed.FS

const sessionCookie = "ikki_session"

type Server struct {
	Cfg          config.Config
	Store        *store.Store
	Registry     *media.Registry
	Version      string
	Log          *slog.Logger
	Imports      *transfer.Jobs
	FillPause    time.Duration // between the new works of a person
	Notifier     *notify.Service
	Integrations *integrations.Service
	Translator   *translate.Service
	Plugins      *plugins.Set

	// Hooks set by optional features. nil = feature not wired.
	Extra []func(mux *http.ServeMux)
	// Notify tells a user about a review, or a reply to it (set when notifications are enabled).
	Notify func(ctx context.Context, userID, actor string, rv *store.Review, commentID string)

	// KeysChanged is told the keys in force, at start and after a change.
	KeysChanged func(config.Providers)
	// TryProvider checks a new key; nil asks the source. Tests replace it.
	TryProvider func(context.Context, media.Provider, media.Lot) error

	keyMu    sync.Mutex
	pluginMu sync.Mutex
	// names of plugins that are taken, by plugin
	pluginClashes map[string][]string
	logins        loginLimiter
	codeFails     loginLimiter       // wrong second-step codes, per user
	codes         pending[codeLogin] // password accepted, code still to come
	setups        pending[string]    // authenticator setups, by the user's ID
	// passkey registrations and logins the browser has not answered yet
	ceremonies pending[ceremony]
	undos      undoLog
	pages      map[string]*template.Template
	oidcState  *oidcClient
	once       sync.Once
}

type ctxKey int

const userKey ctxKey = 1

func UserFrom(ctx context.Context) *store.User {
	u, _ := ctx.Value(userKey).(*store.User)
	return u
}

// Handler builds the HTTP handler.
func (s *Server) Handler() http.Handler {
	s.codeFails.max, s.codeFails.window = maxCodeFails, codeWindow
	s.loadTemplates()
	s.oidcState = &oidcClient{}
	mux := http.NewServeMux()
	static, _ := fs.Sub(staticFS, "static")
	mux.Handle("GET /static/", cacheForever(http.StripPrefix("/static/", http.FileServerFS(static))))
	mux.HandleFunc("GET /manifest.webmanifest", s.manifest)
	mux.HandleFunc("GET /sw.js", s.serviceWorker)
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) { w.Write([]byte("ok")) })

	s.routes(mux)
	for _, f := range s.Extra {
		f(mux)
	}
	return securityHeaders(s.withUser(s.checkOrigin(mux)))
}

func securityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("X-Frame-Options", "DENY")
		h.Set("Referrer-Policy", "same-origin")
		next.ServeHTTP(w, r)
	})
}

func cacheForever(h http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "public, max-age=86400")
		h.ServeHTTP(w, r)
	})
}

// withUser loads the logged-in user from the session cookie or a bearer token.
func (s *Server) withUser(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ctx := r.Context()
		var uid string
		if h := r.Header.Get("Authorization"); h != "" {
			// API clients: the token only, never the cookie, because these
			// requests skip the CSRF check
			if strings.HasPrefix(h, "Bearer ") {
				uid = auth.APITokenUser(ctx, s.Store.DB, strings.TrimPrefix(h, "Bearer "))
			}
		} else if c, err := r.Cookie(sessionCookie); err == nil {
			uid = auth.SessionUser(ctx, s.Store.DB, c.Value)
		}
		if uid != "" {
			if u, err := s.Store.User(ctx, uid); err == nil && !u.IsDisabled {
				ctx = context.WithValue(ctx, userKey, u)
			}
		}
		ctx = store.WithTitleLang(ctx, s.lang(r.WithContext(ctx)))
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

// checkOrigin blocks cross-site form posts (CSRF). API calls with a bearer token are allowed.
func (s *Server) checkOrigin(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet || r.Method == http.MethodHead || r.Method == http.MethodOptions {
			next.ServeHTTP(w, r)
			return
		}
		if r.Header.Get("Authorization") != "" || strings.HasPrefix(r.URL.Path, "/hooks/") {
			next.ServeHTTP(w, r)
			return
		}
		origin := r.Header.Get("Origin")
		if origin == "" {
			origin = r.Header.Get("Referer")
		}
		if origin != "" {
			u, err := url.Parse(origin)
			if err != nil || u.Host != r.Host {
				http.Error(w, "cross-site request blocked", http.StatusForbidden)
				return
			}
		}
		next.ServeHTTP(w, r)
	})
}

// requireUser wraps a handler that needs a logged-in user.
// requireSession is requireUser for how one logs in: only the browser session,
// never an API token.
func (s *Server) requireSession(h func(w http.ResponseWriter, r *http.Request, u *store.User)) http.HandlerFunc {
	next := s.requireUser(h)
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "" {
			s.errorPage(w, r, http.StatusForbidden, "error.forbidden")
			return
		}
		next(w, r)
	}
}

func (s *Server) requireUser(h func(w http.ResponseWriter, r *http.Request, u *store.User)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		u := UserFrom(r.Context())
		if u == nil {
			if strings.HasPrefix(r.URL.Path, "/api/") {
				http.Error(w, `{"error":"unauthorized"}`, http.StatusUnauthorized)
				return
			}
			http.Redirect(w, r, "/auth/login?next="+url.QueryEscape(r.URL.RequestURI()), http.StatusSeeOther)
			return
		}
		h(w, r, u)
	}
}

func (s *Server) requireAdmin(h func(w http.ResponseWriter, r *http.Request, u *store.User)) http.HandlerFunc {
	return s.requireUser(func(w http.ResponseWriter, r *http.Request, u *store.User) {
		if !u.IsAdmin() {
			s.errorPage(w, r, http.StatusForbidden, "error.forbidden")
			return
		}
		h(w, r, u)
	})
}

func (s *Server) lang(r *http.Request) string {
	if u := UserFrom(r.Context()); u != nil && u.Preferences.Language != "" {
		return u.Preferences.Language
	}
	if c, err := r.Cookie("ikki_lang"); err == nil {
		return i18n.Normalize(c.Value, s.Cfg.DefaultLang)
	}
	return i18n.Normalize(r.Header.Get("Accept-Language"), s.Cfg.DefaultLang)
}

func (s *Server) setSession(w http.ResponseWriter, token string) {
	http.SetCookie(w, &http.Cookie{Name: sessionCookie, Value: token, Path: "/", HttpOnly: true,
		Secure: s.Cfg.SecureCookies, SameSite: http.SameSiteLaxMode, Expires: time.Now().Add(auth.SessionTTL)})
}

func (s *Server) clearSession(w http.ResponseWriter) {
	http.SetCookie(w, &http.Cookie{Name: sessionCookie, Value: "", Path: "/", HttpOnly: true, MaxAge: -1})
}

// flash messages travel in a short-lived cookie.
func setFlash(w http.ResponseWriter, key string) {
	http.SetCookie(w, &http.Cookie{Name: "ikki_flash", Value: url.QueryEscape(key), Path: "/", MaxAge: 30, HttpOnly: true, SameSite: http.SameSiteLaxMode})
}

func takeFlash(w http.ResponseWriter, r *http.Request) string {
	c, err := r.Cookie("ikki_flash")
	if err != nil {
		return ""
	}
	http.SetCookie(w, &http.Cookie{Name: "ikki_flash", Value: "", Path: "/", MaxAge: -1})
	v, _ := url.QueryUnescape(c.Value)
	return v
}

func back(w http.ResponseWriter, r *http.Request, fallback string) {
	http.Redirect(w, r, localPath(r.FormValue("next"), fallback), http.StatusSeeOther)
}

// localPath returns to when it is a path on this site, else fallback:
// "//host" and "/\host" lead elsewhere in browsers.
func localPath(to, fallback string) string {
	if to == "" || !strings.HasPrefix(to, "/") || strings.HasPrefix(to, "//") || strings.ContainsAny(to, "\\\r\n") {
		return fallback
	}
	return to
}

func atoi(s string, def int) int {
	n, err := strconv.Atoi(strings.TrimSpace(s))
	if err != nil {
		return def
	}
	return n
}

// atof reads a number a person typed; anything that is not a finite number is 0.
func atof(s string) float64 {
	f, err := strconv.ParseFloat(strings.TrimSpace(s), 64)
	if err != nil || math.IsNaN(f) || math.IsInf(f, 0) {
		return 0
	}
	return f
}

func (s *Server) errorPage(w http.ResponseWriter, r *http.Request, code int, key string) {
	w.WriteHeader(code)
	s.render(w, r, "error", map[string]any{"Code": code, "Message": key})
}

func (s *Server) serverError(w http.ResponseWriter, r *http.Request, err error) {
	if errors.Is(err, media.ErrNotFound) {
		s.errorPage(w, r, http.StatusNotFound, "error.not_found")
		return
	}
	s.Log.Error("request failed", "path", r.URL.Path, "err", err)
	s.errorPage(w, r, http.StatusInternalServerError, "error.internal")
}

func (s *Server) manifest(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/manifest+json")
	v := url.QueryEscape(s.Version) // icons are cached for a day; a new version shows at once
	fmt.Fprintf(w, `{"name":"ikki","short_name":"ikki","start_url":"/","display":"standalone","background_color":"#1a1b1e","theme_color":"#1a1b1e",
"icons":[{"src":"/static/icon.svg?v=%[1]s","sizes":"any","type":"image/svg+xml"},
{"src":"/static/icon-192.png?v=%[1]s","sizes":"192x192","type":"image/png"},
{"src":"/static/icon-512.png?v=%[1]s","sizes":"512x512","type":"image/png"},
{"src":"/static/icon-maskable-512.png?v=%[1]s","sizes":"512x512","type":"image/png","purpose":"maskable"}]}`, v)
}

func (s *Server) serviceWorker(w http.ResponseWriter, r *http.Request) {
	b, _ := staticFS.ReadFile("static/sw.js")
	w.Header().Set("Content-Type", "text/javascript")
	w.Header().Set("Cache-Control", "no-cache")
	w.Write(b)
}
