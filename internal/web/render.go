package web

import (
	"bytes"
	"embed"
	"fmt"
	"html/template"
	"io/fs"
	"math"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/rurutheGeek/ikki/internal/db"
	"github.com/rurutheGeek/ikki/internal/i18n"
	"github.com/rurutheGeek/ikki/internal/media"
	"github.com/rurutheGeek/ikki/internal/plugins"
	"github.com/rurutheGeek/ikki/internal/store"
)

// page is the data every template gets.
type page struct {
	Lang    string
	User    *store.User
	Users   []*store.User
	Lots    []media.Lot
	Flash   string
	Path    string
	Version string
	Cfg     any
	Data    map[string]any
	Plugins []*plugins.Plugin // those the user turned on
	Unread  int               // notifications
}

func (s *Server) funcs() template.FuncMap {
	return template.FuncMap{
		"t":         func(lang, key string, args ...any) string { return i18n.T(lang, key, args...) },
		"lotName":   lotName,
		"genreName": i18n.Genre,
		"isCompany": func(p *store.Person) bool {
			return strings.HasPrefix(p.Identifier, "company:") || strings.HasPrefix(p.Identifier, "studio:")
		},
		"statusOf":    statusOf,
		"released":    func(lang string, m *store.Metadata) string { return released(lang, m, time.Now()) },
		"parts":       func(lang string, m *store.Metadata) []string { return releasedParts(lang, m, time.Now()) },
		"unfinished":  func(m *store.Metadata) bool { return media.Unfinished(m.ProductionStatus) },
		"sourceName":  func(lang string, s media.Source) string { return i18n.Name(lang, "source.", string(s)) },
		"nameOf":      i18n.Name,
		"has":         slices.Contains[[]string],
		"stateName":   stateName,
		"listName":    listName,
		"lotOf":       lotOf,
		"word":        word,
		"lotHas":      func(l media.Lot, part string) bool { return l.Has(part) },
		"ownLot":      media.Lot.Own,
		"states":      media.Lot.States,
		"formStates":  formStates,
		"timeLabel":   timeLabel,
		"sortNames":   sortNames,
		"workFields":  workFields,
		"entryFields": entryFields,
		"cardField":   cardField,
		"fieldInputs": fieldInputs,
		"lotIcon":     lotIcon,
		"icon":        icon,
		"rating":      formatRating,
		"ratingInput": ratingInputValue,
		"ratingValue": func(scale store.ReviewScale, v any) string { // without the "/5"
			n, _, _ := strings.Cut(formatRating(scale, v), "/")
			return n
		},
		"ratingDiff": func(scale store.ReviewScale, a, b float64) string { // between the two values as they are shown
			return trimFloat(math.Abs(atof(ratingInputValue(scale, &a)) - atof(ratingInputValue(scale, &b))))
		},
		"stars":       stars,
		"date":        formatDate,
		"datetime":    formatDateTime,
		"ago":         ago,
		"pct":         func(f float64) string { return fmt.Sprintf("%.0f%%", f) },
		"query":       url.QueryEscape,
		"join":        strings.Join,
		"add":         func(a, b int) int { return a + b },
		"sub":         func(a, b int) int { return a - b },
		"mul":         func(a, b int) int { return a * b },
		"pageNumbers": pageNumbers,
		"seq": func(a, b int) []int {
			var out []int
			for i := a; i <= b; i++ {
				out = append(out, i)
			}
			return out
		},
		"dict": func(kv ...any) map[string]any {
			m := map[string]any{}
			for i := 0; i+1 < len(kv); i += 2 {
				m[fmt.Sprint(kv[i])] = kv[i+1]
			}
			return m
		},
		"deref": func(f *float64) float64 {
			if f == nil {
				return 0
			}
			return *f
		},
		"nl2br": func(s string) template.HTML {
			return template.HTML(strings.ReplaceAll(template.HTMLEscapeString(s), "\n", "<br>"))
		},
		"inList": func(v string, list []string) bool {
			for _, x := range list {
				if x == v {
					return true
				}
			}
			return false
		},
		"menu":           shownMenu,
		"shownLots":      shownLots,
		"pluginPages":    pluginPages,
		"pluginHome":     pluginHome,
		"pluginTabs":     pluginTabs,
		"pluginStyles":   pluginStyles,
		"pluginSetup":    pluginSetup,
		"under":          func(p, dir string) bool { return p == dir || strings.HasPrefix(p, dir+"/") },
		"minutes":        formatMinutes,
		"hoursPart":      func(m int) string { return nonZero(m / 60) },
		"minutesPart":    func(m int) string { return nonZero(m % 60) },
		"reviewProgress": reviewProgress,
		"cardPosition":   cardPosition,
		"counts":         func(l media.Lot) bool { return store.Counter(l, store.SeenExtra{}) != "" },
		"average": func(xs []store.OtherRating) float64 {
			sum := 0.0
			for _, x := range xs {
				sum += x.Rating
			}
			return sum / float64(max(len(xs), 1))
		},
		"long":  func(s string) bool { return len([]rune(s)) > 220 || strings.Count(s, "\n") > 4 },
		"list":  func(v ...string) []string { return v },
		"first": first,
		"mul20": func(i int) float64 { return float64(i * 20) },
		"pctOf": func(n, total int) string {
			if total <= 0 {
				return "0%"
			}
			return fmt.Sprintf("%.0f%%", float64(n)*100/float64(total))
		},
		"reviewRating": func(r any) *float64 {
			if rv, ok := r.(*store.Review); ok && rv != nil {
				return rv.Rating
			}
			return nil
		},
		"initial": func(s string) string {
			for _, r := range s {
				return string(r)
			}
			return "?"
		},
		"seenExtra": func(x *store.Seen) store.SeenExtra {
			if x == nil {
				return store.SeenExtra{}
			}
			return x.Extra
		},
		"queryWithout": func(q url.Values, keys ...string) string {
			c := url.Values{}
			for k, v := range q {
				if !slices.Contains(keys, k) {
					c[k] = v
				}
			}
			return c.Encode()
		},
	}
}

// loadTemplates parses the templates into one set, so that the parts the pages
// share are in memory once. Every page file defines "title" and "content";
// they get the name of the page here.
func (s *Server) loadTemplates() {
	s.once.Do(func() {
		s.tmpl = template.Must(template.New("").Funcs(s.funcs()).ParseFS(templateFS, "templates/_*.html"))
		entries, _ := fs.Glob(templateFS, "templates/*.html")
		for _, e := range entries {
			name := strings.TrimSuffix(strings.TrimPrefix(e, "templates/"), ".html")
			if strings.HasPrefix(name, "_") {
				continue
			}
			b, err := templateFS.ReadFile(e)
			if err != nil {
				panic(err)
			}
			text := strings.NewReplacer(`{{define "title"}}`, `{{define "title:`+name+`"}}`,
				`{{define "content"}}`, `{{define "content:`+name+`"}}`).Replace(string(b))
			text += `{{define "page:` + name + `"}}{{template "layout_top" .}}{{template "title:` + name + `" .}}` +
				`{{template "layout_body" .}}{{template "content:` + name + `" .}}{{template "layout_end" .}}{{end}}`
			template.Must(s.tmpl.New(e).Parse(text))
		}
	})
}

func (s *Server) newPage(w http.ResponseWriter, r *http.Request, data map[string]any) page {
	p := page{Lang: s.lang(r), User: UserFrom(r.Context()), Path: r.URL.Path, Version: s.Version, Data: data,
		Lots: s.Registry.EnabledLots(), Flash: takeFlash(w, r)}
	if p.User != nil {
		p.Users, _ = s.Store.Users(r.Context())
		p.Plugins = s.pluginsOf(p.User)
		p.Unread = s.Store.UnreadNotifications(r.Context(), p.User.ID)
	}
	return p
}

func (s *Server) render(w http.ResponseWriter, r *http.Request, name string, data map[string]any) {
	t := s.tmpl.Lookup("page:" + name)
	if t == nil {
		http.Error(w, "template "+name+" missing", http.StatusInternalServerError)
		return
	}
	var buf bytes.Buffer
	if err := t.Execute(&buf, s.newPage(w, r, data)); err != nil {
		s.Log.Error("render", "template", name, "err", err)
		http.Error(w, "render error", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	buf.WriteTo(w)
}

// formatRating shows a 0..100 rating on the user's scale.
func formatRating(scale store.ReviewScale, v any) string {
	var f float64
	switch x := v.(type) {
	case *float64:
		if x == nil {
			return ""
		}
		f = *x
	case float64:
		f = x
	default:
		return ""
	}
	switch scale {
	case store.OutOfTen:
		return trimFloat(math.Round(f/10*10)/10) + "/10"
	case store.OutOfHundred:
		return fmt.Sprintf("%.0f%%", f)
	case store.ThreePointSmiley:
		switch {
		case f >= 66.6:
			return "😀"
		case f >= 33.3:
			return "😐"
		default:
			return "😞"
		}
	default:
		return trimFloat(math.Round(f/20*2)/2) + "/5"
	}
}

// ratingInputValue converts 0..100 to the value shown in the rating input.
func ratingInputValue(scale store.ReviewScale, v *float64) string {
	if v == nil {
		return ""
	}
	switch scale {
	case store.OutOfTen:
		return trimFloat(math.Round(*v) / 10)
	case store.OutOfHundred:
		return trimFloat(math.Round(*v))
	case store.ThreePointSmiley:
		switch {
		case *v >= 66.6:
			return "3"
		case *v >= 33.3:
			return "2"
		default:
			return "1"
		}
	default:
		return trimFloat(math.Round(*v/20*2) / 2)
	}
}

// RatingFromInput converts the scale value to 0..100.
func RatingFromInput(scale store.ReviewScale, s string) *float64 {
	s = strings.TrimSpace(s)
	if s == "" {
		return nil
	}
	f, err := strconv.ParseFloat(s, 64)
	if err != nil || math.IsNaN(f) || math.IsInf(f, 0) {
		return nil
	}
	var v float64
	switch scale {
	case store.OutOfTen:
		v = f * 10
	case store.OutOfHundred:
		v = f
	case store.ThreePointSmiley:
		smiley, ok := map[float64]float64{1: 20, 2: 50, 3: 100}[math.Round(f)]
		if !ok {
			return nil
		}
		v = smiley
	default:
		v = f * 20
	}
	v = math.Max(0, math.Min(100, v))
	return &v
}

func trimFloat(f float64) string {
	s := fmt.Sprintf("%.1f", f)
	return strings.TrimSuffix(s, ".0")
}

// stars returns 5 entries: "full", "half" or "empty".
func stars(v any) []string {
	var f float64
	switch x := v.(type) {
	case *float64:
		if x == nil {
			return nil
		}
		f = *x
	case float64:
		f = x
	}
	n := math.Round(f/20*2) / 2
	out := make([]string, 5)
	for i := range out {
		switch {
		case n >= float64(i+1):
			out[i] = "full"
		case n >= float64(i)+0.5:
			out[i] = "half"
		default:
			out[i] = "empty"
		}
	}
	return out
}

func formatDate(s string) string {
	if s == "" {
		return ""
	}
	t := db.ParseTime(s)
	if t.IsZero() {
		return s
	}
	return t.Local().Format("2006-01-02")
}

func formatDateTime(s string) string {
	t := db.ParseTime(s)
	if t.IsZero() {
		return s
	}
	return t.Local().Format("2006-01-02 15:04")
}

func ago(lang, s string) string {
	t := db.ParseTime(s)
	if t.IsZero() {
		return ""
	}
	d := time.Since(t)
	switch {
	case d < time.Minute:
		return i18n.T(lang, "time.just_now")
	case d < time.Hour:
		return i18n.T(lang, "time.minutes_ago", int(d.Minutes()))
	case d < 24*time.Hour:
		return i18n.T(lang, "time.hours_ago", int(d.Hours()))
	case d < 30*24*time.Hour:
		return i18n.T(lang, "time.days_ago", int(d.Hours()/24))
	}
	return t.Local().Format("2006-01-02")
}

// pageNumbers lists the pages a pager links to; 0 stands for a gap. With more
// than seven pages there are always seven entries, so the buttons do not move.
func pageNumbers(page, pages int) []int {
	if pages > 7 {
		switch {
		case page <= 4:
			return []int{1, 2, 3, 4, 5, 0, pages}
		case page >= pages-3:
			return []int{1, 0, pages - 4, pages - 3, pages - 2, pages - 1, pages}
		default:
			return []int{1, 0, page - 1, page, page + 1, 0, pages}
		}
	}
	var out []int
	for i := 1; i <= pages; i++ {
		out = append(out, i)
	}
	return out
}

func positionParts(lang string, x store.SeenExtra) []string {
	var at []string
	if x.Season > 0 && x.Episode > 0 {
		at = append(at, i18n.T(lang, "review.until_season_episode", x.Season, x.Episode))
	} else if x.Episode > 0 {
		at = append(at, i18n.T(lang, "review.until_episode", x.Episode))
	}
	if x.PodcastEpisode > 0 {
		at = append(at, i18n.T(lang, "review.until_episode", x.PodcastEpisode))
	}
	if x.Volume > 0 {
		at = append(at, i18n.T(lang, "review.until_volume", x.Volume))
	}
	if x.Chapter > 0 {
		at = append(at, i18n.T(lang, "review.until_chapter", strconv.FormatFloat(x.Chapter, 'f', -1, 64)))
	}
	return at
}

// cardPosition is how far the user is, on a card of the home page.
func cardPosition(lang string, it store.UserMediaItem) string {
	if at := positionParts(lang, it.Position); len(at) > 0 {
		return strings.Join(at, " ")
	}
	if it.Minutes > 0 {
		return formatMinutes(lang, it.Minutes)
	}
	if it.Progress > 0 {
		return fmt.Sprintf("%.0f%%", it.Progress)
	}
	return ""
}

// reviewProgress is the line under a reviewer's name: state, how far, time and platforms.
func reviewProgress(lang string, p *store.ReviewProgress) string {
	if p == nil {
		return ""
	}
	out := []string{stateName(lang, p.Lot, p.State)}
	if p.State != media.Completed {
		at := positionParts(lang, p.Position)
		if len(at) == 0 && p.Progress > 0 {
			at = append(at, fmt.Sprintf("%.0f%%", p.Progress))
		}
		out = append(out, at...)
	}
	if p.Minutes > 0 {
		out = append(out, formatMinutes(lang, p.Minutes))
	}
	if len(p.Platforms) > 0 {
		out = append(out, strings.Join(p.Platforms, ", "))
	}
	for _, f := range entryFields(lang, p.Lot, p.Position) {
		out = append(out, strings.TrimSpace(f.Text+strings.Join(f.Rows, ", ")))
	}
	return strings.Join(out, " · ")
}

// nonZero leaves an input empty instead of showing 0.
func nonZero(n int) string {
	if n <= 0 {
		return ""
	}
	return strconv.Itoa(n)
}

func formatMinutes(lang string, m int) string {
	if m <= 0 {
		return ""
	}
	if m < 60 {
		return i18n.T(lang, "time.minutes", m)
	}
	return i18n.T(lang, "time.hours_minutes", m/60, m%60)
}

//go:embed icons/*.svg
var iconFS embed.FS

var icons = func() map[string]template.HTML {
	m := map[string]template.HTML{}
	files, _ := fs.Glob(iconFS, "icons/*.svg")
	for _, f := range files {
		b, _ := iconFS.ReadFile(f)
		m[strings.TrimSuffix(strings.TrimPrefix(f, "icons/"), ".svg")] = template.HTML(strings.TrimSpace(string(b)))
	}
	return m
}()

func icon(name string) template.HTML { return icons[name] }
