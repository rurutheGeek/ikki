package web

import (
	"context"
	"net/http"

	"github.com/rurutheGeek/ikki/internal/store"
	"github.com/rurutheGeek/ikki/internal/translate"
)

// translatedDescription is the Japanese description shown to readers whose
// language is Japanese, when an administrator turned translation on.
func (s *Server) translatedDescription(ctx context.Context, r *http.Request, m *store.Metadata) string {
	if s.lang(r) != translate.Lang {
		return ""
	}
	return s.translations(ctx, m)[translate.Lang]
}

// translations maps a language to the work's translated description, while
// translation is on.
func (s *Server) translations(ctx context.Context, m *store.Metadata) map[string]string {
	out := map[string]string{}
	if s.Translator == nil || m.Description == "" {
		return out
	}
	if on, err := s.TranslationEnabled(ctx); err != nil || !on {
		return out
	}
	if v, _ := s.Store.Translation(ctx, m.ID, translate.Lang); v != "" {
		out[translate.Lang] = v
	}
	return out
}

// TranslationEnabled is the switch, unless IKKI_TRANSLATION fixes it.
func (s *Server) TranslationEnabled(ctx context.Context) (bool, error) {
	switch s.Cfg.Translation {
	case "on":
		return true, nil
	case "off":
		return false, nil
	}
	return s.Store.TranslationEnabled(ctx)
}

func (s *Server) translationPage(w http.ResponseWriter, r *http.Request, u *store.User) {
	ctx := r.Context()
	on, err := s.TranslationEnabled(ctx)
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	done, _ := s.Store.TranslatedCount(ctx, translate.Lang)
	var st translate.Status
	if s.Translator != nil {
		st = s.Translator.Status()
	}
	s.render(w, r, "translation", map[string]any{"On": on, "Fixed": s.Cfg.Translation != "", "Status": st, "Done": done})
}

func (s *Server) translationPost(w http.ResponseWriter, r *http.Request, u *store.User) {
	if s.Cfg.Translation != "" {
		s.errorPage(w, r, http.StatusConflict, "error.forbidden")
		return
	}
	on := r.FormValue("enabled") == "on"
	if err := s.Store.SetTranslationEnabled(r.Context(), on); err != nil {
		s.serverError(w, r, err)
		return
	}
	if s.Translator != nil {
		s.Translator.Wake()
	}
	setFlash(w, "flash.saved")
	back(w, r, "/settings/translation")
}

func (s *Server) translationJSON(ctx context.Context) (map[string]any, error) {
	on, err := s.TranslationEnabled(ctx)
	if err != nil {
		return nil, err
	}
	done, _ := s.Store.TranslatedCount(ctx, translate.Lang)
	st := translate.Status{State: translate.StateOff}
	if s.Translator != nil {
		st = s.Translator.Status()
	}
	return map[string]any{"enabled": on, "fixed": s.Cfg.Translation != "", "state": st.State, "error": st.Err, "translated": done, "pending": st.Pending}, nil
}

func (s *Server) apiTranslation(w http.ResponseWriter, r *http.Request, u *store.User) {
	out, err := s.translationJSON(r.Context())
	if err != nil {
		apiFail(w, err, "translation")
		return
	}
	writeJSON(w, 200, out)
}

func (s *Server) apiTranslationUpdate(w http.ResponseWriter, r *http.Request, u *store.User) {
	if !u.IsAdmin() {
		apiErr(w, 403, "admins only")
		return
	}
	var in struct {
		Enabled *bool `json:"enabled"`
	}
	if !decode(w, r, &in) {
		return
	}
	if in.Enabled != nil && s.Cfg.Translation != "" {
		apiErr(w, 409, "translation is fixed by IKKI_TRANSLATION")
		return
	}
	if in.Enabled != nil {
		if err := s.Store.SetTranslationEnabled(r.Context(), *in.Enabled); err != nil {
			apiFail(w, err, "translation")
			return
		}
		if s.Translator != nil {
			s.Translator.Wake()
		}
	}
	s.apiTranslation(w, r, u)
}
