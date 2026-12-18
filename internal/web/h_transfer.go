package web

import (
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"time"

	"github.com/rurutheGeek/ikki/internal/store"
	"github.com/rurutheGeek/ikki/internal/transfer"
)

func (s *Server) importsPage(w http.ResponseWriter, r *http.Request, u *store.User) {
	reports, _ := s.Imports.Reports(r.Context(), u.ID)
	type conv struct {
		Name   string
		Fields []transfer.Field
	}
	var cs []conv
	for _, n := range s.Imports.Names() {
		cs = append(cs, conv{Name: n, Fields: s.Imports.Converters[n].Fields()})
	}
	s.render(w, r, "imports", map[string]any{"Converters": cs, "Reports": reports, "Running": s.Imports.Running(u.ID)})
}

func (s *Server) importStart(w http.ResponseWriter, r *http.Request, u *store.User) {
	r.Body = http.MaxBytesReader(w, r.Body, maxImportSize)
	if err := r.ParseMultipartForm(8 << 20); err != nil && !errors.Is(err, http.ErrNotMultipart) {
		s.errorPage(w, r, http.StatusBadRequest, "error.bad_request")
		return
	}
	source := r.FormValue("source")
	c, ok := s.Imports.Converters[source]
	if !ok {
		s.errorPage(w, r, http.StatusBadRequest, "error.bad_request")
		return
	}
	opts := map[string]string{}
	var file io.Reader
	for _, f := range c.Fields() {
		if f.Type == "file" {
			fh, _, err := r.FormFile(f.Name)
			if err == nil {
				defer fh.Close()
				file = fh
			} else if f.Required {
				setFlash(w, "import.file_required")
				back(w, r, "/settings/imports")
				return
			}
			continue
		}
		opts[f.Name] = r.FormValue(f.Name)
		if f.Required && opts[f.Name] == "" {
			setFlash(w, "import.missing_field")
			back(w, r, "/settings/imports")
			return
		}
	}
	if _, err := s.Imports.Start(u.ID, source, opts, file); errors.Is(err, transfer.ErrBusy) {
		setFlash(w, "import.busy")
	} else if err != nil {
		s.serverError(w, r, err)
		return
	} else {
		setFlash(w, "import.started")
	}
	http.Redirect(w, r, "/settings/imports", http.StatusSeeOther)
}

func (s *Server) exportDownload(w http.ResponseWriter, r *http.Request, u *store.User) {
	w.Header().Set("Content-Type", "application/json")
	// the name goes through mime so quotes or non-ASCII in it cannot break the header
	w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment",
		map[string]string{"filename": fmt.Sprintf("ikki-%s-%s.json", u.Name, time.Now().Format("20060102"))}))
	if err := transfer.Export(r.Context(), s.Store, u.ID, w); err != nil {
		s.Log.Error("export failed", "err", err)
	}
}
