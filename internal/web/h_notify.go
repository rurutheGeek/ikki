package web

import (
	"net/http"
	"strings"

	"github.com/rurutheGeek/ikki/internal/notify"
	"github.com/rurutheGeek/ikki/internal/store"
)

func (s *Server) notificationsPage(w http.ResponseWriter, r *http.Request, u *store.User) {
	ps, err := s.Notifier.Platforms(r.Context(), u.ID)
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	s.render(w, r, "notifications", map[string]any{"Platforms": ps, "Kinds": notify.Platforms})
}

func (s *Server) notificationsPost(w http.ResponseWriter, r *http.Request, u *store.User) {
	ctx := r.Context()
	id := r.FormValue("id")
	var err error
	switch r.FormValue("action") {
	case "add":
		lot := r.FormValue("lot")
		settings := map[string]string{}
		for _, f := range notify.FieldsFor(lot) {
			if v := strings.TrimSpace(r.FormValue(lot + "_" + f)); v != "" {
				settings[f] = v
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
			setFlash(w, "notify.test_failed")
			back(w, r, "/settings/notifications")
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
