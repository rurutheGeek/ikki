package web

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"html/template"
	"net/http"
	"net/url"
	"path"
	"strings"
	"time"

	"github.com/rurutheGeek/ikki/internal/i18n"
	"github.com/rurutheGeek/ikki/internal/media"
	"github.com/rurutheGeek/ikki/internal/plugins"
	"github.com/rurutheGeek/ikki/internal/store"
)

const pluginSettings = "/settings/plugins"

// pluginsOf returns the plugins the user turned on.
func (s *Server) pluginsOf(u *store.User) []*plugins.Plugin {
	var out []*plugins.Plugin
	if u == nil {
		return nil
	}
	for _, p := range s.Plugins.All() {
		if u.Preferences.PluginOn(p.ID) {
			out = append(out, p)
		}
	}
	return out
}

// pluginPlace is a place of a plugin, ready for the templates.
type pluginPlace struct {
	Plugin, ID, Title string
	Href              string // pages: its address. home: of the page that shows everything
	Icon              template.HTML
}

func placesOf(ps []*plugins.Plugin, lang string, pick func(*plugins.Plugin) []plugins.Place) []pluginPlace {
	var out []pluginPlace
	for _, p := range ps {
		for _, x := range pick(p) {
			v := pluginPlace{Plugin: p.ID, ID: x.ID, Title: x.Title.In(lang), Icon: icon(x.Icon)}
			if x.SVG != "" {
				v.Icon = template.HTML(x.SVG) // as trusted as the plugin's script
			}
			if v.Icon == "" {
				v.Icon = icon("puzzle")
			}
			if x.Page != "" {
				v.Href = pluginPageURL(p.ID, x.Page)
			}
			out = append(out, v)
		}
	}
	return out
}

func pluginPageURL(plugin, page string) string { return "/p/" + plugin + "/" + page }

func pluginPages(p page) []pluginPlace {
	out := placesOf(p.Plugins, p.Lang, func(x *plugins.Plugin) []plugins.Place { return x.Pages })
	for i := range out {
		out[i].Href = pluginPageURL(out[i].Plugin, out[i].ID)
	}
	return out
}

func pluginHome(p page) []pluginPlace {
	return placesOf(p.Plugins, p.Lang, func(x *plugins.Plugin) []plugins.Place { return x.Home })
}

func pluginTabs(p page) []pluginPlace {
	return placesOf(p.Plugins, p.Lang, func(x *plugins.Plugin) []plugins.Place { return x.ItemTabs })
}

func pluginActions(ps []*plugins.Plugin, lang string) []pluginPlace {
	return placesOf(ps, lang, func(x *plugins.Plugin) []plugins.Place { return x.QuickActions })
}

func pluginFile(p *plugins.Plugin, name string) string {
	return "/plugins/" + p.ID + "/" + name + "?v=" + url.QueryEscape(p.Version)
}

func inPluginSettings(p page) bool { return strings.HasPrefix(p.Path, pluginSettings) }

// pluginStyles are the style sheets of the page. The page to turn plugins off
// has neither these nor the scripts, so that a broken plugin cannot stop it.
func pluginStyles(p page) []string {
	var out []string
	for _, x := range p.Plugins {
		if x.Style && !inPluginSettings(p) {
			out = append(out, pluginFile(x, "style.css"))
		}
	}
	return out
}

// pluginSetup is what plugins.js needs to start the scripts; nil when there is none.
func pluginSetup(p page) map[string]any {
	var scripts []map[string]string
	for _, x := range p.Plugins {
		if x.Script && !inPluginSettings(p) {
			scripts = append(scripts, map[string]string{"id": x.ID, "version": x.Version, "script": pluginFile(x, "main.js")})
		}
	}
	if scripts == nil {
		return nil
	}
	lots := []map[string]string{}
	for _, l := range shownLots(p.User) {
		lots = append(lots, map[string]string{"id": string(l), "name": i18n.T(p.Lang, "lot."+string(l))})
	}
	return map[string]any{"ikki": p.Version, "lang": p.Lang, "plugins": scripts, "lots": lots, "failed": i18n.T(p.Lang, "plugins.error"),
		"user": map[string]any{"id": p.User.ID, "name": p.User.Name, "admin": p.User.IsAdmin(), "review_scale": p.User.Preferences.ReviewScale}}
}

// pluginAsset serves the files of a plugin. Browsers ask each time whether
// they changed, so that an edited plugin shows at once.
func (s *Server) pluginAsset(w http.ResponseWriter, r *http.Request, u *store.User) {
	name := r.PathValue("file")
	b, err := s.Plugins.File(r.PathValue("id"), name)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	sum := sha256.Sum256(b)
	w.Header().Set("ETag", `"`+hex.EncodeToString(sum[:12])+`"`)
	w.Header().Set("Cache-Control", "private, no-cache")
	http.ServeContent(w, r, path.Base(name), time.Time{}, bytes.NewReader(b))
}

// pluginPage is an empty page that a plugin fills.
func (s *Server) pluginPage(w http.ResponseWriter, r *http.Request, u *store.User) {
	p := s.Plugins.Get(r.PathValue("id"))
	if p == nil || !u.Preferences.PluginOn(p.ID) || p.Page(r.PathValue("page")) == nil {
		s.errorPage(w, r, http.StatusNotFound, "error.not_found")
		return
	}
	x := p.Page(r.PathValue("page"))
	s.render(w, r, "plugin", map[string]any{"Plugin": p.ID, "Page": x.ID, "Title": x.Title.In(s.lang(r)), "Rest": r.PathValue("rest")})
}

// cardsPart sends the cards of works, for plugins to show.
func (s *Server) cardsPart(w http.ResponseWriter, r *http.Request, u *store.User) {
	ids := strings.Split(r.FormValue("ids"), ",")
	if len(ids) > 100 {
		http.Error(w, "at most 100 ids", http.StatusBadRequest)
		return
	}
	works, err := s.Store.MetadataMany(r.Context(), ids)
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	p := page{Lang: s.lang(r), User: u}
	var buf bytes.Buffer
	for _, it := range s.cards(r.Context(), u, works) {
		if err := s.pages["plugin"].ExecuteTemplate(&buf, "card", map[string]any{"It": it, "P": p}); err != nil {
			s.serverError(w, r, err)
			return
		}
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	buf.WriteTo(w)
}

// feature serves a page of a part of ikki that users can turn off.
func (s *Server) feature(id string, h func(http.ResponseWriter, *http.Request, *store.User)) http.HandlerFunc {
	return s.requireUser(func(w http.ResponseWriter, r *http.Request, u *store.User) {
		if !u.Preferences.PluginOn(id) {
			s.errorPage(w, r, http.StatusNotFound, "error.not_found")
			return
		}
		h(w, r, u)
	})
}

// ---- settings ----

func (s *Server) pluginsPage(w http.ResponseWriter, r *http.Request, u *store.User) {
	s.Plugins.Load() // folders put there by hand show without a restart
	s.ApplyPlugins()
	s.showPlugins(w, r, "")
}

func (s *Server) showPlugins(w http.ResponseWriter, r *http.Request, failed string) {
	allowed := map[string]bool{}
	var mine, integrations, platforms, others []*plugins.Plugin
	for _, p := range s.Plugins.All() {
		allowed[p.ID] = s.Plugins.State(p.ID).Allows(p)
		if p.InBrowser() {
			mine = append(mine, p)
		}
		switch {
		case p.Native && len(p.Integrations) > 0:
			integrations = append(integrations, p)
		case p.Native && len(p.Notifications) > 0:
			platforms = append(platforms, p)
		case p.Server:
			others = append(others, p)
		}
	}
	s.render(w, r, "plugins", map[string]any{"Mine": mine, "Integrations": integrations, "Platforms": platforms, "Others": others, "Allowed": allowed, "Problems": s.Plugins.Problems(),
		"Failed": failed, "GitHub": r.FormValue("github")})
}

func (s *Server) pluginsPost(w http.ResponseWriter, r *http.Request, u *store.User) {
	if r.FormValue("for") == "server" {
		s.requireAdminSession(s.pluginsServerPost)(w, r)
		return
	}
	on := map[string]bool{}
	for _, id := range r.Form["plugin"] {
		on[id] = true
	}
	pr := u.Preferences
	for _, p := range s.Plugins.All() { // one that is missing at the moment stays as it was
		pr = pr.WithPlugin(p.ID, on[p.ID] && p.InBrowser())
	}
	if err := s.Store.SetPreferences(r.Context(), u.ID, pr); err != nil {
		s.serverError(w, r, err)
		return
	}
	setFlash(w, "flash.saved")
	http.Redirect(w, r, pluginSettings, http.StatusSeeOther)
}

// requireAdminSession is requireAdmin without API tokens: a plugin runs in the
// browser of everyone who turns it on.
func (s *Server) requireAdminSession(h func(http.ResponseWriter, *http.Request, *store.User)) http.HandlerFunc {
	return s.requireSession(func(w http.ResponseWriter, r *http.Request, u *store.User) { s.requireAdmin(h)(w, r) })
}

// pluginBrowse shows the plugins to add and those that come with ikki.
func (s *Server) pluginBrowse(w http.ResponseWriter, r *http.Request, u *store.User) {
	s.Plugins.Load()
	list, err := s.Plugins.Community(r.Context())
	if err != nil {
		s.Log.Warn("the list of plugins", "err", err)
	}
	var pages, integrations, platforms []plugins.Plugin
	for _, p := range s.Plugins.All() {
		if !p.Native {
			continue
		}
		in := *p
		in.Version = s.Plugins.Runner.Version // these have none of their own
		switch {
		case len(in.Integrations) > 0:
			integrations = append(integrations, in)
		case len(in.Notifications) > 0:
			platforms = append(platforms, in)
		default:
			pages = append(pages, in)
		}
	}
	s.render(w, r, "plugin_browse", map[string]any{"List": list, "Failed": err != nil, "Included": []map[string]any{
		{"Title": "plugins.pages", "List": pages}, {"Title": "settings.integrations", "List": integrations}, {"Title": "notify.platforms", "List": platforms}}})
}

func (s *Server) pluginInstall(w http.ResponseWriter, r *http.Request, u *store.User) {
	r.Body = http.MaxBytesReader(w, r.Body, plugins.MaxZip+(1<<20))
	p, err := s.installFrom(r)
	if err != nil {
		w.WriteHeader(http.StatusBadRequest)
		s.showPlugins(w, r, err.Error())
		return
	}
	s.ApplyPlugins()
	s.Log.Info("plugin installed", "id", p.ID, "version", p.Version, "from", p.GitHub.URL(), "by", u.Name)
	setFlash(w, "plugins.installed")
	http.Redirect(w, r, pluginAdminURL(p.ID), http.StatusSeeOther) // shows what it does
}

func (s *Server) installFrom(r *http.Request) (*plugins.Plugin, error) {
	if a := strings.TrimSpace(r.FormValue("github")); a != "" {
		return s.Plugins.InstallGitHub(r.Context(), a)
	}
	f, head, err := r.FormFile("file")
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return s.Plugins.Install(f, head.Size)
}

func (s *Server) pluginRemove(w http.ResponseWriter, r *http.Request, u *store.User) {
	id := r.FormValue("remove")
	if err := s.Plugins.Remove(id); err != nil {
		w.WriteHeader(http.StatusBadRequest)
		s.showPlugins(w, r, err.Error())
		return
	}
	s.ApplyPlugins()
	s.Log.Info("plugin removed", "id", id, "by", u.Name)
	setFlash(w, "flash.deleted")
	http.Redirect(w, r, pluginSettings, http.StatusSeeOther)
}

// ---- API ----

type apiPlugin struct {
	ID       string       `json:"id"`
	Name     plugins.Text `json:"name"`
	Version  string       `json:"version"`
	Author   string       `json:"author,omitempty"`
	Homepage string       `json:"homepage,omitempty"`
	BuiltIn  bool         `json:"built_in"`
	Enabled  bool         `json:"enabled"`
	Server   bool         `json:"server"` // server.js is there and may run
}

func (s *Server) toAPIPlugin(p *plugins.Plugin, pr store.Preferences) apiPlugin {
	return apiPlugin{Server: s.Plugins.State(p.ID).Allows(p), ID: p.ID, Name: p.Name, Version: p.Version, Author: p.Author, Homepage: p.Homepage, BuiltIn: p.Native, Enabled: pr.PluginOn(p.ID)}
}

func (s *Server) apiPlugins(w http.ResponseWriter, r *http.Request, u *store.User) {
	out := []apiPlugin{}
	for _, p := range s.Plugins.All() {
		out = append(out, s.toAPIPlugin(p, u.Preferences))
	}
	writeJSON(w, 200, out)
}

func (s *Server) apiPluginUpdate(w http.ResponseWriter, r *http.Request, u *store.User) {
	var in struct {
		Enabled *bool `json:"enabled"`
	}
	p := s.Plugins.Get(r.PathValue("id"))
	if p == nil {
		apiErr(w, 404, "not found")
		return
	}
	if !decode(w, r, &in) {
		return
	}
	pr := u.Preferences
	if in.Enabled != nil {
		if !p.InBrowser() {
			apiErr(w, 400, "this plugin works for the whole server; an administrator turns it on")
			return
		}
		pr = pr.WithPlugin(p.ID, *in.Enabled)
		if err := s.Store.SetPreferences(r.Context(), u.ID, pr); err != nil {
			apiFail(w, err, "enabled")
			return
		}
	}
	writeJSON(w, 200, s.toAPIPlugin(p, pr))
}

// pluginData checks the plugin and the key before a handler of its data runs.
func (s *Server) pluginData(h func(w http.ResponseWriter, r *http.Request, u *store.User, plugin, key string)) func(http.ResponseWriter, *http.Request, *store.User) {
	return func(w http.ResponseWriter, r *http.Request, u *store.User) {
		id, key := r.PathValue("id"), r.PathValue("key")
		if s.Plugins.Get(id) == nil {
			apiErr(w, 404, "not found")
			return
		}
		if key != "" && !plugins.DataKey.MatchString(key) {
			apiErr(w, 400, plugins.DataKeyRule)
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		h(w, r, u, id, key)
	}
}

func (s *Server) apiPluginData(w http.ResponseWriter, r *http.Request, u *store.User, plugin, _ string) {
	all, err := s.Store.PluginData(r.Context(), u.ID, plugin, r.URL.Query().Get("prefix"))
	if err != nil {
		apiFail(w, err, "data")
		return
	}
	writeJSON(w, 200, all)
}

func (s *Server) apiPluginGet(w http.ResponseWriter, r *http.Request, u *store.User, plugin, key string) {
	v, err := s.Store.PluginValue(r.Context(), u.ID, plugin, key)
	if err != nil {
		apiFail(w, err, "key")
		return
	}
	writeJSON(w, 200, v)
}

func (s *Server) apiPluginPut(w http.ResponseWriter, r *http.Request, u *store.User, plugin, key string) {
	var v json.RawMessage
	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
	if err := json.NewDecoder(r.Body).Decode(&v); err != nil {
		var big *http.MaxBytesError
		if errors.As(err, &big) {
			apiErr(w, 413, "a value has at most 1 MB")
			return
		}
		apiErr(w, 400, "bad json")
		return
	}
	if err := s.Store.SetPluginValue(r.Context(), u.ID, plugin, key, v); err != nil {
		apiFail(w, err, "value")
		return
	}
	writeJSON(w, 200, v)
}

func (s *Server) apiPluginDelete(w http.ResponseWriter, r *http.Request, u *store.User, plugin, key string) {
	if err := s.Store.DeletePluginValue(r.Context(), u.ID, plugin, key); err != nil {
		apiFail(w, err, "key")
		return
	}
	writeJSON(w, 200, map[string]bool{"ok": true})
}

// apiSuggestions lists works the caller may like, best first.
func (s *Server) apiSuggestions(w http.ResponseWriter, r *http.Request, u *store.User) {
	q := r.URL.Query()
	lot, ok := media.ParseLot(q.Get("lot"))
	if !ok && q.Get("lot") != "" {
		apiErr(w, 400, "unknown lot")
		return
	}
	limit, offset := pageOf(r, 30, 100)
	works, more, err := s.Store.SuggestedWorks(r.Context(), u.ID, store.SuggestFilter{Lot: lot, Without: u.Preferences.DisabledLots,
		NoNSFW: u.Preferences.DisableNSFW, Limit: limit, Offset: offset})
	if err != nil {
		apiFail(w, err, "suggestions")
		return
	}
	type because struct {
		Item   *map[string]any `json:"item,omitempty"`
		User   string          `json:"user,omitempty"`
		UserID string          `json:"user_id,omitempty"`
		Rating float64         `json:"rating,omitempty"`
	}
	type row struct {
		Item    apiItem `json:"item"`
		Score   float64 `json:"score"`
		Because because `json:"because"`
	}
	out := []row{}
	for _, x := range works {
		if x.Metadata == nil {
			continue
		}
		o := row{Item: toAPIItem(x.Metadata), Score: x.Score}
		if m := x.Because; m != nil {
			o.Because.Item = &map[string]any{"id": m.ID, "lot": m.Lot, "title": m.Title}
		} else if p := x.Person; p != nil {
			o.Because.User, o.Because.UserID, o.Because.Rating = p.UserName, p.UserID, p.Rating
		}
		out = append(out, o)
	}
	writeJSON(w, 200, map[string]any{"items": out, "more": more})
}
