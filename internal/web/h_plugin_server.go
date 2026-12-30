package web

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/rurutheGeek/ikki/internal/i18n"
	"github.com/rurutheGeek/ikki/internal/media"
	"github.com/rurutheGeek/ikki/internal/notify"
	"github.com/rurutheGeek/ikki/internal/plugins"
	"github.com/rurutheGeek/ikki/internal/plugins/bridge"
	"github.com/rurutheGeek/ikki/internal/plugins/wire"
	"github.com/rurutheGeek/ikki/internal/store"
)

// ApplyPlugins offers what the allowed plugins add on the server. Call it at
// start and whenever a plugin or a decision about one changes. No plugin
// starts by it.
func (s *Server) ApplyPlugins() {
	s.pluginMu.Lock()
	defer s.pluginMu.Unlock()
	parts := bridge.Collect(s.Plugins, bridge.Own{
		Source:      func(id string) bool { return media.IsOwn(media.Source(id)) },
		Integration: s.Integrations.IsOwn,
		// importers that wait for a key are ikki's too
		Importer: func(id string) bool { return i18n.Has("en", "import.source."+id) },
		Platform: func(id string) bool {
			return slices.ContainsFunc(notify.Platforms, func(p notify.Platform) bool { return p.Lot == id })
		},
	})
	i18n.SetAdded(parts.Texts)
	media.SetKinds(parts.Kinds)
	s.Registry.SetAdded(parts.Sources)
	s.Integrations.SetAdded(parts.Integrations...)
	s.Imports.SetAdded(parts.Importers...)
	s.Notifier.SetAdded(parts.Platforms)
	s.pluginClashes = parts.Clashes
	integrationsOff, platformsOff := map[string]bool{}, map[string]bool{}
	for _, p := range s.Plugins.All() {
		if p.Native && !s.Plugins.State(p.ID).On {
			for _, x := range p.Integrations {
				integrationsOff[x.ID] = true
			}
			for _, x := range p.Notifications {
				platformsOff[x.ID] = true
			}
		}
	}
	s.Integrations.SetOff(integrationsOff)
	s.Notifier.SetOff(platformsOff)
}

// pluginsServerPost turns the parts of ikki that serve everyone on and off.
// What a plugin with a server.js may do is decided on a page of its own.
func (s *Server) pluginsServerPost(w http.ResponseWriter, r *http.Request, u *store.User) {
	for _, p := range s.Plugins.All() {
		on := slices.Contains(r.PostForm["server"], p.ID)
		if !p.Native || !p.OnServer() || on == s.Plugins.State(p.ID).On {
			continue
		}
		if err := s.Plugins.SetState(r.Context(), p.ID, plugins.State{On: on}); err != nil {
			s.serverError(w, r, err)
			return
		}
		s.Log.Info("plugin settings changed", "id", p.ID, "on", on, "by", u.Name)
	}
	s.ApplyPlugins()
	setFlash(w, "flash.saved")
	http.Redirect(w, r, pluginSettings, http.StatusSeeOther)
}

func pluginAdminURL(id string) string { return pluginSettings + "/" + url.PathEscape(id) }

func (s *Server) pluginAdmin(w http.ResponseWriter, r *http.Request, u *store.User) {
	s.Plugins.Load() // a plugin.json edited by hand
	s.ApplyPlugins()
	s.showPluginAdmin(w, r, http.StatusOK, "")
}

// showPluginAdmin is where an administrator sees what a plugin does and decides.
func (s *Server) showPluginAdmin(w http.ResponseWriter, r *http.Request, status int, failed string) {
	p := s.Plugins.Get(r.PathValue("id"))
	if p == nil || p.Native {
		s.errorPage(w, r, http.StatusNotFound, "error.not_found")
		return
	}
	st := s.Plugins.State(p.ID)
	s.pluginMu.Lock()
	clashes := s.pluginClashes[p.ID]
	s.pluginMu.Unlock()
	var added []string // hosts that were not in plugin.json when it was allowed
	if st.On {
		for _, h := range p.Hosts {
			if !slices.Contains(st.Hosts, h) {
				added = append(added, h)
			}
		}
	}
	if status != http.StatusOK {
		w.WriteHeader(status)
	}
	s.render(w, r, "plugin_admin", map[string]any{"P": p, "State": st, "Allowed": st.Allows(p), "CanRun": s.Plugins.Runner.CanRun(),
		"NewHosts": added, "Clashes": clashes, "Failed": failed, "Local": strings.Join(st.Local, "\n")})
}

func (s *Server) pluginAdminPost(w http.ResponseWriter, r *http.Request, u *store.User) {
	p := s.Plugins.Get(r.PathValue("id"))
	if p == nil || p.Native {
		s.errorPage(w, r, http.StatusNotFound, "error.not_found")
		return
	}
	ctx, action := r.Context(), r.FormValue("action")
	if action == "update" {
		s.pluginUpdate(w, r, u, p)
		return
	}
	if !p.Server {
		s.errorPage(w, r, http.StatusBadRequest, "error.bad_request")
		return
	}
	st := s.Plugins.State(p.ID)
	if action == "forbid" {
		st.On = false
	} else {
		local, err := plugins.ParseLocal(r.PostFormValue("local"))
		if err != nil {
			s.showPluginAdmin(w, r, http.StatusBadRequest, err.Error())
			return
		}
		st.Local, st.Values = local, pluginValues(p, st.Values, r)
		if action == "allow" {
			st.On, st.Hosts = true, p.Hosts
		}
		if len(st.Missing(p)) > 0 {
			s.showPluginAdmin(w, r, http.StatusBadRequest, i18n.T(s.lang(r), "sources.missing"))
			return
		}
	}
	if err := s.Plugins.SetState(ctx, p.ID, st); err != nil {
		s.serverError(w, r, err)
		return
	}
	s.ApplyPlugins()
	s.Log.Info("plugin settings changed", "id", p.ID, "action", action, "by", u.Name)
	setFlash(w, "flash.saved")
	http.Redirect(w, r, pluginAdminURL(p.ID), http.StatusSeeOther)
}

// pluginValues reads the settings form. A password left empty stays as it was:
// the page does not show it.
func pluginValues(p *plugins.Plugin, old map[string]string, r *http.Request) map[string]string {
	out := map[string]string{}
	for _, f := range p.Settings {
		v := strings.TrimSpace(r.PostFormValue("set_" + f.Name))
		if v == "" && f.Type == "password" && r.PostFormValue("clear") != f.Name {
			v = old[f.Name]
		}
		if v != "" && len(v) <= maxKeyLen {
			out[f.Name] = v
		}
	}
	return out
}

func (s *Server) pluginUpdate(w http.ResponseWriter, r *http.Request, u *store.User, p *plugins.Plugin) {
	n, err := s.Plugins.Update(r.Context(), p.ID)
	switch {
	case errors.Is(err, plugins.ErrNoChange):
		setFlash(w, "plugins.newest")
	case err != nil:
		s.showPluginAdmin(w, r, http.StatusBadGateway, err.Error())
		return
	default:
		s.ApplyPlugins()
		s.Log.Info("plugin updated", "id", n.ID, "from", p.Version, "to", n.Version, "commit", n.GitHub.Commit, "by", u.Name)
		setFlash(w, "plugins.updated")
	}
	http.Redirect(w, r, pluginAdminURL(p.ID), http.StatusSeeOther)
}

// apiPluginCall runs a method of a plugin's server.js for the caller.
func (s *Server) apiPluginCall(w http.ResponseWriter, r *http.Request, u *store.User) {
	p := s.Plugins.Get(r.PathValue("id"))
	if p == nil {
		apiErr(w, 404, "not found")
		return
	}
	if !s.Plugins.State(p.ID).Allows(p) {
		apiErr(w, 403, "an administrator has to allow this plugin on the server")
		return
	}
	b, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 1<<20))
	if err != nil {
		apiErr(w, 413, "at most 1 MB")
		return
	}
	args := json.RawMessage(bytes.TrimSpace(b))
	if len(args) == 0 {
		args = json.RawMessage("null")
	}
	if !json.Valid(args) {
		apiErr(w, 400, "bad json")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), time.Minute)
	defer cancel()
	var out json.RawMessage
	err = s.Plugins.Call(ctx, p.ID, plugins.Call{Kind: "method", Name: r.PathValue("method"), User: u.ID, Args: map[string]any{
		"args": args, "user": map[string]any{"id": u.ID, "name": u.Name, "admin": u.IsAdmin(), "lang": s.lang(r)}}}, &out)
	if err != nil {
		code := 502
		var e *wire.Error
		if errors.As(err, &e) && e.Status >= 400 && e.Status < 600 {
			code = e.Status
		}
		apiErr(w, code, err.Error())
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, 200, out)
}
