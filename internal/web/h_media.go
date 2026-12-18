package web

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/rurutheGeek/ikki/internal/db"
	"github.com/rurutheGeek/ikki/internal/media"
	"github.com/rurutheGeek/ikki/internal/notify"
	"github.com/rurutheGeek/ikki/internal/store"
)

const pageSize = 30

func (s *Server) lotFromPath(w http.ResponseWriter, r *http.Request) (media.Lot, bool) {
	l, ok := media.ParseLot(r.PathValue("lot"))
	if !ok {
		s.errorPage(w, r, http.StatusNotFound, "error.not_found")
	}
	return l, ok
}

func (s *Server) mediaList(w http.ResponseWriter, r *http.Request, u *store.User) {
	lot, ok := s.lotFromPath(w, r)
	if !ok {
		return
	}
	q := r.URL.Query()
	pg := max(atoi(q.Get("page"), 1), 1)
	f := store.ListFilter{Lot: lot, Query: q.Get("q"), State: q.Get("state"), Rated: q.Get("rated"), Genre: q.Get("genre"),
		Collection: q.Get("collection"), Sort: q.Get("sort"), Desc: q.Get("order") != "asc", Limit: pageSize, Offset: (pg - 1) * pageSize}
	items, total, err := s.Store.UserMedia(r.Context(), u.ID, f)
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	cols, _ := s.Store.Collections(r.Context(), u.ID)
	s.render(w, r, "media_list", map[string]any{"Lot": lot, "Items": items, "Total": total, "Page": pg,
		"Pages": (total + pageSize - 1) / pageSize, "Filter": f, "Collections": cols, "Query": q})
}

func (s *Server) mediaSearch(w http.ResponseWriter, r *http.Request, u *store.User) {
	lot, ok := s.lotFromPath(w, r)
	if !ok {
		return
	}
	q := r.URL.Query()
	sources := s.Registry.SourcesFor(lot)
	src := media.Source(q.Get("source"))
	if len(sources) > 0 && !containsSource(sources, src) {
		src = sources[0]
	}
	query := strings.TrimSpace(q.Get("q"))
	pg := min(max(atoi(q.Get("page"), 1), 1), maxSearchPage)
	data := map[string]any{"Lot": lot, "Sources": sources, "Source": src, "Q": query, "Page": pg}
	if query != "" && src != "" {
		p, _ := s.Registry.Get(src)
		ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
		res, err := p.Search(ctx, lot, query, pg)
		cancel()
		if err != nil {
			s.Log.Warn("search failed", "source", src, "err", err)
			data["Error"] = err.Error()
		}
		type row struct {
			media.SearchItem
			ID    string
			State string
		}
		var rows []row
		for _, it := range res.Items {
			it.Lot, it.Source = lot, src
			rw := row{SearchItem: it}
			if m, err := s.Store.MetadataBySource(r.Context(), src, lot, it.Identifier); err == nil {
				rw.ID = m.ID
				if x := s.Store.LatestSeen(r.Context(), u.ID, m.ID); x != nil {
					rw.State = string(x.State)
				}
			}
			rows = append(rows, rw)
		}
		data["Results"] = rows
		data["HasNext"] = res.HasNext
	}
	s.render(w, r, "media_search", data)
}

func containsSource(list []media.Source, s media.Source) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

// openItem turns a search result into a stored work and shows it.
func (s *Server) openItem(w http.ResponseWriter, r *http.Request, u *store.User) {
	q := r.URL.Query()
	lot, ok := media.ParseLot(q.Get("lot"))
	if !ok || q.Get("identifier") == "" {
		s.errorPage(w, r, http.StatusBadRequest, "error.bad_request")
		return
	}
	src := media.Source(q.Get("source"))
	if p, ok := s.Registry.Get(src); !ok || !slices.Contains(p.Lots(), lot) {
		// only sources this server has, so the details can be checked
		s.errorPage(w, r, http.StatusBadRequest, "error.bad_request")
		return
	}
	img := q.Get("image")
	if !strings.HasPrefix(img, "https://") && !strings.HasPrefix(img, "http://") {
		img = ""
	}
	it := media.SearchItem{Lot: lot, Source: src, Identifier: q.Get("identifier"),
		Title: q.Get("title"), Image: img, PublishYear: atoi(q.Get("year"), 0)}
	if it.Title == "" {
		it.Title = it.Identifier
	}
	id, err := s.Store.EnsurePartial(r.Context(), it)
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	http.Redirect(w, r, "/item/"+id, http.StatusSeeOther)
}

// staleAfter is how long full details are kept before they are fetched again on view.
const staleAfter = 7 * 24 * time.Hour

// ensureDetails fetches full details when the stored row is partial or stale.
func (s *Server) ensureDetails(ctx context.Context, m *store.Metadata, force bool) (*store.Metadata, error) {
	if m.Source == media.Custom {
		return m, nil
	}
	if !force && !m.IsPartial && time.Since(db.ParseTime(m.LastUpdatedOn)) < staleAfter {
		return m, nil
	}
	p, ok := s.Registry.Get(m.Source)
	if !ok {
		return m, nil
	}
	ctx, cancel := context.WithTimeout(ctx, 25*time.Second)
	defer cancel()
	d, err := p.Details(ctx, m.Lot, m.Identifier)
	if err != nil {
		if m.IsPartial {
			return m, err
		}
		s.Log.Warn("refresh failed", "id", m.ID, "err", err)
		return m, nil
	}
	d.Lot, d.Source, d.Identifier = m.Lot, m.Source, m.Identifier
	if _, err := s.Store.SaveDetails(ctx, d); err != nil {
		return m, err
	}
	s.afterDetailsSaved(ctx, m.ID, d)
	return s.Store.Metadata(ctx, m.ID)
}

// afterDetailsSaved records release dates for the calendar.
func (s *Server) afterDetailsSaved(ctx context.Context, id string, d media.Details) {
	s.Store.ReplaceCalendar(ctx, id, d)
}

func (s *Server) itemPage(w http.ResponseWriter, r *http.Request, u *store.User) {
	ctx := r.Context()
	m, err := s.Store.Metadata(ctx, r.PathValue("id"))
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	var fetchErr string
	if m2, err := s.ensureDetails(ctx, m, false); err != nil {
		fetchErr = err.Error()
	} else {
		m = m2
	}
	genres, _ := s.Store.MetadataGenres(ctx, m.ID)
	people, _ := s.Store.MetadataPeople(ctx, m.ID)
	groups, _ := s.Store.MetadataGroups(ctx, m.ID)
	sugg, _ := s.Store.Suggestions(ctx, m.ID)
	history, _ := s.Store.History(ctx, u.ID, m.ID)
	reviews, _ := s.Store.EntityReviews(ctx, u.ID, "metadata", m.ID)
	inCols, _ := s.Store.EntityCollections(ctx, u.ID, "metadata", m.ID)
	cols, _ := s.Store.Collections(ctx, u.ID)
	avg, nRatings := s.Store.AverageRating(ctx, u.ID, "metadata", m.ID)
	var mine *store.Review
	for _, rv := range reviews {
		if rv.UserID == u.ID {
			mine = rv
			break
		}
	}
	var current *store.Seen
	if len(history) > 0 && (history[0].State == media.InProgress || history[0].State == media.OnAHold) {
		current = history[0]
	}
	others := map[string]*store.Seen{}
	users, _ := s.Store.Users(ctx)
	for _, other := range users {
		if other.ID == u.ID {
			continue
		}
		if x := s.Store.LatestSeen(ctx, other.ID, m.ID); x != nil {
			others[other.Name] = x
		}
	}
	s.render(w, r, "item", map[string]any{"M": m, "Genres": genres, "People": people, "Groups": groups,
		"Suggestions": sugg, "History": history, "Current": current, "Reviews": reviews, "Mine": mine,
		"InCollections": inCols, "Collections": cols, "Avg": avg, "NRatings": nRatings, "Others": others,
		"FetchError": fetchErr, "Today": time.Now().Format("2006-01-02")})
}

func (s *Server) itemRefresh(w http.ResponseWriter, r *http.Request, u *store.User) {
	m, err := s.Store.Metadata(r.Context(), r.PathValue("id"))
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	if _, err := s.ensureDetails(r.Context(), m, true); err != nil {
		setFlash(w, "flash.refresh_failed")
	} else {
		setFlash(w, "flash.refreshed")
	}
	http.Redirect(w, r, "/item/"+m.ID, http.StatusSeeOther)
}

func seenFromForm(r *http.Request) store.Seen {
	return store.Seen{
		State:      media.SeenState(r.FormValue("state")),
		Progress:   atof(r.FormValue("progress")),
		StartedOn:  r.FormValue("started_on"),
		FinishedOn: r.FormValue("finished_on"),
		Extra: store.SeenExtra{
			Season: atoi(r.FormValue("season"), 0), Episode: atoi(r.FormValue("episode"), 0),
			Chapter: atof(r.FormValue("chapter")), Volume: atoi(r.FormValue("volume"), 0),
			PodcastEpisode: atoi(r.FormValue("podcast_episode"), 0), Platform: strings.TrimSpace(r.FormValue("platform")),
			Completion: r.FormValue("completion"),
		},
		ManualMinutes:     atoi(r.FormValue("minutes"), 0),
		ProviderWatchedOn: strings.TrimSpace(r.FormValue("provider_watched_on")),
	}
}

func validState(st media.SeenState) bool {
	switch st {
	case media.InProgress, media.OnAHold, media.Dropped, media.Completed:
		return true
	}
	return false
}

func (s *Server) seenAdd(w http.ResponseWriter, r *http.Request, u *store.User) {
	m, err := s.Store.Metadata(r.Context(), r.PathValue("id"))
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	x := seenFromForm(r)
	x.UserID, x.MetadataID = u.ID, m.ID
	if !validState(x.State) {
		x.State = media.InProgress
	}
	if x.Progress == 0 {
		x.Progress = store.ProgressFor(m, x.Extra)
	}
	today := time.Now().Format("2006-01-02")
	if x.State == media.InProgress && x.StartedOn == "" && r.FormValue("dates") != "none" {
		x.StartedOn = today
	}
	if x.State == media.Completed && x.FinishedOn == "" && r.FormValue("dates") != "none" {
		x.FinishedOn = today
	}
	if _, err := s.Store.AddSeen(r.Context(), x); err != nil {
		s.serverError(w, r, err)
		return
	}
	s.pushCompleted(r.Context(), u.ID, m.ID, x.State, x.Extra)
	setFlash(w, "flash.saved")
	back(w, r, "/item/"+m.ID)
}

func (s *Server) seenUpdate(w http.ResponseWriter, r *http.Request, u *store.User) {
	old, err := s.Store.Seen(r.Context(), r.PathValue("id"))
	if err != nil || old.UserID != u.ID {
		s.errorPage(w, r, http.StatusNotFound, "error.not_found")
		return
	}
	m, err := s.Store.Metadata(r.Context(), old.MetadataID)
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	x := seenFromForm(r)
	x.ID, x.UserID, x.MetadataID = old.ID, u.ID, old.MetadataID
	if !validState(x.State) {
		x.State = old.State
	}
	if r.FormValue("progress") == "" {
		if p := store.ProgressFor(m, x.Extra); p > 0 {
			x.Progress = p
		} else {
			x.Progress = old.Progress
		}
	}
	if x.State == media.Completed && x.FinishedOn == "" && old.FinishedOn == "" {
		x.FinishedOn = time.Now().Format("2006-01-02")
	} else if x.FinishedOn == "" {
		x.FinishedOn = old.FinishedOn
	}
	if x.StartedOn == "" {
		x.StartedOn = old.StartedOn
	}
	if err := s.Store.UpdateSeen(r.Context(), x); err != nil {
		s.serverError(w, r, err)
		return
	}
	if old.State != media.Completed {
		s.pushCompleted(r.Context(), u.ID, old.MetadataID, x.State, x.Extra)
	}
	setFlash(w, "flash.saved")
	back(w, r, "/item/"+old.MetadataID)
}

func (s *Server) seenDelete(w http.ResponseWriter, r *http.Request, u *store.User) {
	old, err := s.Store.Seen(r.Context(), r.PathValue("id"))
	if err != nil || old.UserID != u.ID {
		s.errorPage(w, r, http.StatusNotFound, "error.not_found")
		return
	}
	if err := s.Store.DeleteSeen(r.Context(), u.ID, old.ID); err != nil {
		s.serverError(w, r, err)
		return
	}
	setFlash(w, "flash.deleted")
	back(w, r, "/item/"+old.MetadataID)
}

func (s *Server) customPage(w http.ResponseWriter, r *http.Request, u *store.User) {
	lot, ok := s.lotFromPath(w, r)
	if !ok {
		return
	}
	s.render(w, r, "custom", map[string]any{"Lot": lot})
}

func (s *Server) customPost(w http.ResponseWriter, r *http.Request, u *store.User) {
	lot, ok := s.lotFromPath(w, r)
	if !ok {
		return
	}
	title := strings.TrimSpace(r.FormValue("title"))
	if title == "" {
		w.WriteHeader(http.StatusBadRequest)
		s.render(w, r, "custom", map[string]any{"Lot": lot, "Error": "custom.title_required"})
		return
	}
	d := media.Details{Lot: lot, Title: title, Description: strings.TrimSpace(r.FormValue("description")),
		PublishYear: atoi(r.FormValue("publish_year"), 0), PublishDate: r.FormValue("publish_date")}
	if img := strings.TrimSpace(r.FormValue("image")); img != "" && (strings.HasPrefix(img, "https://") || strings.HasPrefix(img, "http://")) {
		d.Images = []string{img}
	}
	for _, g := range strings.Split(r.FormValue("genres"), ",") {
		if g = strings.TrimSpace(g); g != "" {
			d.Genres = append(d.Genres, g)
		}
	}
	for _, c := range strings.Split(r.FormValue("creators"), ",") {
		if c = strings.TrimSpace(c); c != "" {
			d.FreeCreators = append(d.FreeCreators, media.FreeCreator{Name: c, Role: "Creator"})
		}
	}
	sp := &d.Specifics
	sp.Episodes = atoi(r.FormValue("episodes"), 0)
	sp.Chapters = atof(r.FormValue("chapters"))
	sp.Volumes = atoi(r.FormValue("volumes"), 0)
	sp.Pages = atoi(r.FormValue("pages"), 0)
	sp.Runtime = atoi(r.FormValue("runtime"), 0)
	if p := strings.TrimSpace(r.FormValue("platforms")); p != "" {
		for _, x := range strings.Split(p, ",") {
			if x = strings.TrimSpace(x); x != "" {
				sp.Platforms = append(sp.Platforms, x)
			}
		}
	}
	id, err := s.Store.CreateCustom(r.Context(), u.ID, d)
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	s.Store.TouchUserEntity(r.Context(), u.ID, "metadata", id)
	http.Redirect(w, r, "/item/"+id, http.StatusSeeOther)
}

var errBadRequest = errors.New("bad request")

// FillDetails loads full details for a stored work (used after imports).
func (s *Server) FillDetails(ctx context.Context, metadataID string) {
	m, err := s.Store.Metadata(ctx, metadataID)
	if err != nil {
		return
	}
	s.ensureDetails(ctx, m, false)
}

// RefreshForMonitor re-fetches a work and reports changes for notifications.
func (s *Server) RefreshForMonitor(ctx context.Context, metadataID string) (notify.Changes, error) {
	old, err := s.Store.Metadata(ctx, metadataID)
	if err != nil {
		return notify.Changes{}, err
	}
	m, err := s.ensureDetails(ctx, old, true)
	if err != nil {
		return notify.Changes{}, err
	}
	ch := notify.Changes{Title: m.Title}
	if !old.IsPartial {
		if n := episodeCount(m) - episodeCount(old); n > 0 {
			ch.NewEpisodes = n
		}
		if old.ProductionStatus != "" && m.ProductionStatus != old.ProductionStatus {
			ch.StatusChanged = m.ProductionStatus
		}
	}
	ch.ReleasedToday = m.PublishDate == time.Now().Format("2006-01-02")
	return ch, nil
}

func episodeCount(m *store.Metadata) int {
	sp := m.Specifics
	n := sp.Episodes + int(sp.Chapters) + len(sp.PodcastEpisodes)
	for _, se := range sp.Seasons {
		n += len(se.Episodes)
	}
	return n
}
