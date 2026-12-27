package web

import (
	"context"
	"net/http"
	"slices"
	"strings"

	"github.com/rurutheGeek/ikki/internal/integrations"
	"github.com/rurutheGeek/ikki/internal/media"
	"github.com/rurutheGeek/ikki/internal/store"
)

func (s *Server) integrationsPage(w http.ResponseWriter, r *http.Request, u *store.User) {
	s.showIntegrations(w, r, u, "")
}

// showIntegrations opens the form at the provider that was sent, when that failed.
func (s *Server) showIntegrations(w http.ResponseWriter, r *http.Request, u *store.User, failed string) {
	list, err := s.Integrations.List(r.Context(), u.ID)
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	type prov struct {
		Name   string
		Kind   string
		Fields []integrations.Field
		Login  string
		Open   bool
	}
	var ps []prov
	usable := map[string]bool{}
	for _, n := range s.Integrations.Providers() {
		usable[n] = true
		ps = append(ps, prov{Name: n, Kind: s.Integrations.Kind(n), Fields: s.Integrations.FieldsFor(n), Login: s.Integrations.LoginURL(n), Open: n == r.FormValue("provider")})
	}
	if !slices.ContainsFunc(ps, func(p prov) bool { return p.Open }) && len(ps) > 0 {
		ps[0].Open = true
	}
	if failed != "" {
		w.WriteHeader(http.StatusBadRequest)
	}
	s.render(w, r, "integrations", map[string]any{"List": list, "Providers": ps, "Usable": usable, "BaseURL": s.Cfg.BaseURL, "Failed": failed})
}

func (s *Server) integrationsPost(w http.ResponseWriter, r *http.Request, u *store.User) {
	ctx := r.Context()
	id := r.FormValue("id")
	var err error
	switch r.FormValue("action") {
	case "create":
		prov := r.FormValue("provider")
		settings := map[string]string{}
		for _, f := range s.Integrations.FieldsFor(prov) {
			if v := strings.TrimSpace(r.FormValue(prov + "_" + f.Name)); v != "" {
				settings[f.Name] = v
			}
		}
		if r.FormValue("never_pause") == "on" {
			settings["never_pause"] = "on"
		}
		_, err = s.Integrations.Create(ctx, u.ID, prov, strings.TrimSpace(r.FormValue("name")), settings, atof(r.FormValue("min")), atof(r.FormValue("max")))
		if err != nil {
			s.showIntegrations(w, r, u, err.Error())
			return
		}
	case "delete":
		err = s.Integrations.Delete(ctx, u.ID, id)
	case "disable":
		err = s.Integrations.SetDisabled(ctx, u.ID, id, true)
	case "enable":
		err = s.Integrations.SetDisabled(ctx, u.ID, id, false)
	case "run":
		err = s.Integrations.RunNow(ctx, u.ID, id)
	}
	if err != nil {
		s.Log.Warn("integration action failed", "err", err)
		setFlash(w, "integrations.failed")
	} else {
		setFlash(w, "flash.saved")
	}
	http.Redirect(w, r, "/settings/integrations", http.StatusSeeOther)
}

// push tells push integrations about an event. metadata only.
func (s *Server) push(ctx context.Context, userID, kind string, c *store.Collection, metadataID string) {
	if s.Integrations == nil {
		return
	}
	m, err := s.Store.Metadata(ctx, metadataID)
	if err != nil {
		return
	}
	s.Integrations.Event(ctx, userID, integrations.PushEvent{Kind: kind, Collection: c.Name, CollectionSystem: c.System,
		Metadata: integrations.PushMetadata{Lot: m.Lot, Source: m.Source, Identifier: m.Identifier, Title: m.Title, ExternalIDs: m.ExternalIDs}})
}

func (s *Server) pushCompleted(ctx context.Context, userID, metadataID string, st media.SeenState, extra store.SeenExtra) {
	if st != media.Completed || s.Integrations == nil {
		return
	}
	m, err := s.Store.Metadata(ctx, metadataID)
	if err != nil {
		return
	}
	s.Integrations.Event(ctx, userID, integrations.PushEvent{Kind: "completed",
		Metadata: integrations.PushMetadata{Lot: m.Lot, Source: m.Source, Identifier: m.Identifier, Title: m.Title, ExternalIDs: m.ExternalIDs,
			Season: extra.Season, Episode: extra.Episode}})
}
