package web

import (
	"errors"
	"net/http"

	"github.com/rurutheGeek/ikki/internal/media"
	"github.com/rurutheGeek/ikki/internal/store"
)

func (s *Server) sourcesPage(w http.ResponseWriter, r *http.Request, u *store.User) {
	s.renderSources(w, r, "", "")
}

// renderSources shows the page; failed names the source whose key did not work.
func (s *Server) renderSources(w http.ResponseWriter, r *http.Request, failed, detail string) {
	s.render(w, r, "sources", map[string]any{"Keys": s.sourceKeys(r.Context()), "Failed": failed, "Detail": detail})
}

func (s *Server) sourcesPost(w http.ResponseWriter, r *http.Request, u *store.User) {
	k, ok := keyedByID(r.FormValue("service"))
	if !ok {
		s.errorPage(w, r, http.StatusNotFound, "error.not_found")
		return
	}
	var err error
	if r.FormValue("action") == "delete" {
		err = s.deleteKeys(r.Context(), k)
	} else {
		values := map[string]string{}
		for _, f := range k.Fields {
			values[f.ID] = r.PostFormValue(f.ID)
		}
		err = s.saveKeys(r.Context(), k, values)
	}
	var rejected keyRejected
	switch {
	case errors.As(err, &rejected):
		s.Log.Warn("source key rejected", "source", k.ID, "err", err)
		w.WriteHeader(http.StatusBadRequest)
		s.renderSources(w, r, k.ID, rejected.Error())
		return
	case errors.Is(err, errKeyMissing):
		setFlash(w, "sources.missing")
	case errors.Is(err, errKeyFromEnv):
		setFlash(w, "error.forbidden")
	case err != nil:
		s.serverError(w, r, err)
		return
	default:
		setFlash(w, "flash.saved")
	}
	http.Redirect(w, r, "/settings/sources#"+k.ID, http.StatusSeeOther)
}

// credit names a source in use, and links to it.
type credit struct {
	Source media.Source
	URL    string
}

var sourceSites = map[media.Source]string{
	media.AniList: "https://anilist.co", media.Audible: "https://www.audible.com", media.GiantBomb: "https://www.giantbomb.com",
	media.GoogleBooks: "https://books.google.com", media.Hardcover: "https://hardcover.app", media.IGDB: "https://www.igdb.com",
	media.ITunes: "https://www.apple.com/itunes/", media.ListenNotes: "https://www.listennotes.com",
	media.MangaUpdates: "https://www.mangaupdates.com", media.Metron: "https://metron.cloud", media.MusicBrainz: "https://musicbrainz.org",
	media.MyAnimeList: "https://myanimelist.net", media.OpenLibrary: "https://openlibrary.org", media.Spotify: "https://www.spotify.com",
	media.TMDB: "https://www.themoviedb.org", media.TVDB: "https://thetvdb.com", media.VNDB: "https://vndb.org",
	media.YoutubeMusic: "https://music.youtube.com",
}

// creditsPage names where the data comes from, as the sources' terms ask.
func (s *Server) creditsPage(w http.ResponseWriter, r *http.Request, u *store.User) {
	var list []credit
	tmdb := false
	for _, src := range s.Registry.Sources() {
		if p, ok := s.Registry.Get(src); ok {
			if x, ok := p.(interface{ Site() string }); ok && x.Site() != "" { // of a plugin
				list = append(list, credit{src, x.Site()})
				continue
			}
		}
		if src == media.TMDB {
			tmdb = true
			continue
		}
		if url := sourceSites[src]; url != "" {
			list = append(list, credit{src, url})
		}
	}
	// works fetched earlier stay after the key is removed, and so does the credit
	if !tmdb {
		s.Store.DB.QueryRowContext(r.Context(), `SELECT EXISTS(SELECT 1 FROM metadata WHERE source = ?)`, media.TMDB).Scan(&tmdb)
	}
	s.render(w, r, "credits", map[string]any{"Sources": list, "TMDB": tmdb})
}

// ---- API (administrators only) ----

func (s *Server) sourceKeysJSON(r *http.Request) []map[string]any {
	out := []map[string]any{}
	for _, k := range s.sourceKeys(r.Context()) {
		var fields []string
		for _, f := range k.Fields {
			fields = append(fields, f.ID)
		}
		lots := k.Lots
		if lots == nil {
			lots = []media.Lot{}
		}
		out = append(out, map[string]any{"id": k.ID, "name": k.Name, "lots": lots, "fields": fields,
			"set": k.Set, "from_environment": k.FromEnv, "link": k.Link})
	}
	return out
}

func (s *Server) apiSourceKeys(w http.ResponseWriter, r *http.Request, u *store.User) {
	if !u.IsAdmin() {
		apiErr(w, 403, "admins only")
		return
	}
	writeJSON(w, 200, map[string]any{"sources": s.sourceKeysJSON(r)})
}

func (s *Server) apiSourceKeySave(w http.ResponseWriter, r *http.Request, u *store.User) {
	if !u.IsAdmin() {
		apiErr(w, 403, "admins only")
		return
	}
	k, ok := keyedByID(r.PathValue("id"))
	if !ok {
		apiErr(w, 404, "not found")
		return
	}
	var values map[string]string
	if !decode(w, r, &values) {
		return
	}
	s.apiSourceKeyResult(w, r, k.ID, s.saveKeys(r.Context(), k, values))
}

func (s *Server) apiSourceKeyDelete(w http.ResponseWriter, r *http.Request, u *store.User) {
	if !u.IsAdmin() {
		apiErr(w, 403, "admins only")
		return
	}
	k, ok := keyedByID(r.PathValue("id"))
	if !ok {
		apiErr(w, 404, "not found")
		return
	}
	s.apiSourceKeyResult(w, r, k.ID, s.deleteKeys(r.Context(), k))
}

func (s *Server) apiSourceKeyResult(w http.ResponseWriter, r *http.Request, id string, err error) {
	var rejected keyRejected
	switch {
	case errors.As(err, &rejected):
		s.Log.Warn("source key rejected", "source", id, "err", err)
		apiErr(w, 422, "the key does not work: "+rejected.Error())
	case errors.Is(err, errKeyMissing):
		apiErr(w, 400, err.Error())
	case errors.Is(err, errKeyFromEnv):
		apiErr(w, 409, err.Error())
	case err != nil:
		apiFail(w, err, "source key")
	default:
		writeJSON(w, 200, map[string]any{"sources": s.sourceKeysJSON(r)})
	}
}
