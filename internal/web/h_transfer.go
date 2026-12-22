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
		if c, ok := s.Imports.Lookup(n); ok {
			cs = append(cs, conv{Name: n, Fields: c.Fields()})
		}
	}
	s.render(w, r, "imports", map[string]any{"Converters": cs, "Reports": reports, "Running": s.Imports.Running(u.ID)})
}

// importRequest reads an import form: the converter name, its option fields
// and the uploaded file. errKey names what is missing.
func (s *Server) importRequest(w http.ResponseWriter, r *http.Request) (source string, opts map[string]string, file io.Reader, cleanup func(), errKey string) {
	cleanup = func() {}
	r.Body = http.MaxBytesReader(w, r.Body, maxImportSize)
	if err := r.ParseMultipartForm(8 << 20); err != nil && !errors.Is(err, http.ErrNotMultipart) {
		return "", nil, nil, cleanup, "error.bad_request"
	}
	source = r.FormValue("source")
	c, ok := s.Imports.Lookup(source)
	if !ok {
		return "", nil, nil, cleanup, "error.bad_request"
	}
	opts = map[string]string{}
	for _, f := range c.Fields() {
		if f.Type == "file" {
			fh, _, err := r.FormFile(f.Name)
			if err == nil {
				file, cleanup = fh, func() { fh.Close() }
			} else if f.Required {
				return "", nil, nil, cleanup, "import.file_required"
			}
			continue
		}
		opts[f.Name] = r.FormValue(f.Name)
		if f.Required && opts[f.Name] == "" {
			return "", nil, nil, cleanup, "import.missing_field"
		}
	}
	return source, opts, file, cleanup, ""
}

func (s *Server) importStart(w http.ResponseWriter, r *http.Request, u *store.User) {
	source, opts, file, cleanup, errKey := s.importRequest(w, r)
	defer cleanup()
	switch errKey {
	case "":
	case "error.bad_request":
		s.errorPage(w, r, http.StatusBadRequest, errKey)
		return
	default:
		setFlash(w, errKey)
		back(w, r, "/settings/imports")
		return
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
