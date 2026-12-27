package web

import (
	"net/http"
	"strings"

	"github.com/rurutheGeek/ikki/internal/store"
)

// noticesPage lists the notifications. Opening it reads them; those that were
// new stand out this once.
func (s *Server) noticesPage(w http.ResponseWriter, r *http.Request, u *store.User) {
	pg := max(atoi(r.URL.Query().Get("page"), 1), 1)
	ns, err := s.Store.Notifications(r.Context(), u.ID, pageSize+1, (pg-1)*pageSize)
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	pages := pg
	if len(ns) > pageSize {
		ns, pages = ns[:pageSize], pg+1
	}
	if !strings.Contains(r.Header.Get("Sec-Purpose"), "prefetch") {
		s.Store.ReadNotifications(r.Context(), u.ID, "")
	}
	s.render(w, r, "notices", map[string]any{"Notices": ns, "Page": pg, "Pages": pages})
}

func (s *Server) notificationsPage(w http.ResponseWriter, r *http.Request, u *store.User) {
	s.showNotifications(w, r, u, "")
}

func (s *Server) showNotifications(w http.ResponseWriter, r *http.Request, u *store.User, failed string) {
	ps, err := s.Notifier.Platforms(r.Context(), u.ID)
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	kinds, usable := s.Notifier.Kinds(), map[string]bool{}
	for _, k := range kinds {
		usable[k.Lot] = true
	}
	s.render(w, r, "notifications", map[string]any{"Platforms": ps, "Kinds": kinds, "Usable": usable, "Failed": failed})
}

func (s *Server) notificationsPost(w http.ResponseWriter, r *http.Request, u *store.User) {
	ctx := r.Context()
	id := r.FormValue("id")
	var err error
	switch r.FormValue("action") {
	case "add":
		lot := r.FormValue("lot")
		settings := map[string]string{}
		k, _ := s.Notifier.Kind(lot)
		for _, f := range k.Fields {
			if v := strings.TrimSpace(r.FormValue(lot + "_" + f.Name)); v != "" {
				settings[f.Name] = v
			}
		}
		err = s.Notifier.AddPlatform(ctx, u.ID, lot, strings.TrimSpace(r.FormValue("description")), settings)
	case "delete":
		err = s.Notifier.DeletePlatform(ctx, u.ID, id)
	case "disable":
		err = s.Notifier.SetPlatformDisabled(ctx, u.ID, id, true)
	case "enable":
		err = s.Notifier.SetPlatformDisabled(ctx, u.ID, id, false)
		s.Notifier.EnsureMonitor()
	case "test":
		if e := s.Notifier.TestPlatform(ctx, u.ID, id); e != nil {
			w.WriteHeader(http.StatusBadGateway)
			s.showNotifications(w, r, u, e.Error())
			return
		}
		setFlash(w, "notify.test_sent")
		back(w, r, "/settings/notifications")
		return
	}
	if err != nil {
		setFlash(w, "error.bad_request")
	} else {
		setFlash(w, "flash.saved")
	}
	back(w, r, "/settings/notifications")
}
