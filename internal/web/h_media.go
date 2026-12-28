package web

import (
	"context"
	"errors"
	"math"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/rurutheGeek/ikki/internal/db"
	"github.com/rurutheGeek/ikki/internal/media"
	"github.com/rurutheGeek/ikki/internal/notify"
	"github.com/rurutheGeek/ikki/internal/store"
)

const pageSize = 30

// addOthers fills in what other people rated the works of a list.
func (s *Server) addOthers(ctx context.Context, u *store.User, items []store.UserMediaItem) {
	works := make([]*store.Metadata, len(items))
	for i := range items {
		works[i] = items[i].Metadata
	}
	if err := s.Store.AddOthers(ctx, u.ID, works); err != nil {
		s.Log.Error("ratings of others", "err", err)
	}
}

// cards are works as the user's cards show them.
func (s *Server) cards(ctx context.Context, u *store.User, works []*store.Metadata) []store.UserMediaItem {
	items, err := s.Store.Cards(ctx, u.ID, works)
	if err != nil {
		s.Log.Error("cards", "err", err)
	}
	return items
}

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
	s.Store.AddMemos(r.Context(), u.ID, items)
	s.addOthers(r.Context(), u, items)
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
		data["Results"] = s.searchRows(r.Context(), u, lot, src, res.Items)
		data["HasNext"] = res.HasNext
	}
	s.render(w, r, "media_search", data)
}

// searchRow is a search result, with the user's marks when the work is stored.
type searchRow struct {
	media.SearchItem
	Item *store.UserMediaItem
}

func (s *Server) searchRows(ctx context.Context, u *store.User, lot media.Lot, src media.Source, found []media.SearchItem) []searchRow {
	rows := make([]searchRow, 0, len(found))
	for _, it := range found {
		it.Lot, it.Source = lot, src
		row := searchRow{SearchItem: it}
		if m, err := s.Store.MetadataBySource(ctx, src, lot, it.Identifier); err == nil {
			if c := s.cards(ctx, u, []*store.Metadata{m}); len(c) == 1 {
				row.Item = &c[0]
			}
		}
		rows = append(rows, row)
	}
	return rows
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
	it, ok := s.searchResult(w, r)
	if !ok {
		return
	}
	id, err := s.Store.EnsurePartial(r.Context(), it)
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	http.Redirect(w, r, "/item/"+id, http.StatusSeeOther)
}

// searchResult reads the search result named in the query, without storing it.
// On failure it has answered the request.
func (s *Server) searchResult(w http.ResponseWriter, r *http.Request) (media.SearchItem, bool) {
	q := r.URL.Query()
	lot, ok := media.ParseLot(q.Get("lot"))
	if !ok || q.Get("identifier") == "" {
		s.errorPage(w, r, http.StatusBadRequest, "error.bad_request")
		return media.SearchItem{}, false
	}
	src := media.Source(q.Get("source"))
	if p, ok := s.Registry.Get(src); !ok || !slices.Contains(p.Lots(), lot) {
		// only sources this server has, so the details can be checked
		s.errorPage(w, r, http.StatusBadRequest, "error.bad_request")
		return media.SearchItem{}, false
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
	return it, true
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
	full, err := s.fetchDetails(ctx, m)
	if err != nil && !full.IsPartial {
		s.Log.Warn("refresh failed", "id", m.ID, "err", err)
		return full, nil
	}
	return full, err
}

// fetchDetails asks the source for the details of a work and stores them. The
// work it returns is the newest one there is, also together with an error.
func (s *Server) fetchDetails(ctx context.Context, m *store.Metadata) (*store.Metadata, error) {
	p, ok := s.Registry.Get(m.Source)
	if !ok {
		return m, nil
	}
	ctx, cancel := context.WithTimeout(ctx, 25*time.Second)
	defer cancel()
	d, err := p.Details(ctx, m.Lot, m.Identifier)
	if errors.Is(err, media.ErrNotFound) && !m.IsPartial {
		s.Store.ReleasedChecked(ctx, m.ID) // gone: not worth asking every hour
	}
	if err != nil {
		return m, err
	}
	d.Lot, d.Source, d.Identifier = m.Lot, m.Source, m.Identifier
	uncounted := s.fillVolumes(ctx, m, &d)
	if _, err := s.Store.SaveDetails(ctx, d); err != nil {
		return m, err
	}
	s.afterDetailsSaved(ctx, m.ID, d)
	if uncounted == nil {
		s.Store.ReleasedChecked(ctx, m.ID)
	}
	full, err := s.Store.Metadata(ctx, m.ID)
	if err != nil {
		return m, err
	}
	return full, uncounted
}

// afterDetailsSaved records release dates for the calendar.
func (s *Server) afterDetailsSaved(ctx context.Context, id string, d media.Details) {
	s.Store.ReplaceCalendar(ctx, id, d)
	if s.Translator != nil && d.Description != "" {
		s.Translator.Nudge()
	}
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
	s.Store.ReadNotifications(ctx, u.ID, m.ID)
	genres, _ := s.Store.MetadataGenres(ctx, m.ID)
	people, _ := s.Store.MetadataPeople(ctx, m.ID)
	groups, _ := s.Store.MetadataGroups(ctx, m.ID)
	sugg, _ := s.Store.Suggestions(ctx, m.ID)
	history, _ := s.Store.History(ctx, u.ID, m.ID)
	reviews, _ := s.Store.EntityReviews(ctx, u.ID, "metadata", m.ID)
	cols, _ := s.Store.Collections(ctx, u.ID)
	avg, nRatings := s.Store.AverageRating(ctx, u.ID, "metadata", m.ID)
	mine, _ := s.Store.RatedReview(ctx, u.ID, m.ID)
	// the user's own review is the form; the rest is listed, and the ratings of others lead there
	listed, reviewOf := []*store.Review{}, map[string]string{}
	for _, x := range reviews {
		if mine != nil && x.ID == mine.ID {
			continue
		}
		listed = append(listed, x)
		if x.Rating != nil && reviewOf[x.UserID] == "" {
			reviewOf[x.UserID] = x.ID
		}
	}
	s.Store.AddOthers(ctx, u.ID, []*store.Metadata{m})
	lists, _ := s.quickLists(ctx, u, m.ID)
	marks, _ := s.Store.CardMarks(ctx, u.ID, m.ID)
	scale := u.Preferences.ReviewScale
	rating := ratingInputValue(scale, marks.Rating)
	s.render(w, r, "item", map[string]any{"M": m, "Genres": genres, "People": people, "Groups": groups,
		"Suggestions": s.cards(ctx, u, sugg), "History": history, "Reviews": listed, "ReviewOf": reviewOf, "Mine": mine,
		"Marks": marks, "Choices": quickRatings(scale, rating), "Rating": rating, "Lists": lists,
		"Collections": cols, "Memo": marks.Memo, "Avg": avg, "NRatings": nRatings,
		"InLibrary": s.Store.InLibrary(ctx, u.ID, m.ID), "FetchError": fetchErr, "Today": time.Now().Format("2006-01-02"),
		"Translated": s.translatedDescription(ctx, r, m)})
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

// itemDelete takes a work out of the user's own library.
func (s *Server) itemDelete(w http.ResponseWriter, r *http.Request, u *store.User) {
	m, err := s.Store.Metadata(r.Context(), r.PathValue("id"))
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	if err := s.Store.ForgetMetadata(r.Context(), u.ID, m.ID); err != nil {
		s.serverError(w, r, err)
		return
	}
	setFlash(w, "flash.deleted")
	http.Redirect(w, r, "/media/"+string(m.Lot), http.StatusSeeOther)
}

// keepUnsent keeps what a form did not ask about. The state buttons send only
// the state, and pressing one must not erase the time or the platform.
func keepUnsent(x, old *store.Seen, form url.Values) {
	if !form.Has("hours") && !form.Has("minutes") {
		x.ManualMinutes = old.ManualMinutes
	}
	if !form.Has("provider_watched_on") {
		x.ProviderWatchedOn = old.ProviderWatchedOn
	}
	for name, keep := range map[string]func(){
		"season":          func() { x.Extra.Season = old.Extra.Season },
		"episode":         func() { x.Extra.Episode = old.Extra.Episode },
		"chapter":         func() { x.Extra.Chapter = old.Extra.Chapter },
		"volume":          func() { x.Extra.Volume = old.Extra.Volume },
		"podcast_episode": func() { x.Extra.PodcastEpisode = old.Extra.PodcastEpisode },
		"platform":        func() { x.Extra.Platform = old.Extra.Platform },
		"completion":      func() { x.Extra.Completion = old.Extra.Completion },
	} {
		if !form.Has(name) {
			keep()
		}
	}
}

// minutesFromInput adds up the two time fields. Hours may be written as game
// launchers show them: "4.1", "4.1時間", "1,234.5 hours". Hours with a decimal
// point are the whole time, so minutes left over in the other field do not count.
func minutesFromInput(hours, minutes string) int {
	h := strings.Map(func(r rune) rune {
		switch {
		case r >= '０' && r <= '９':
			return r - '０' + '0'
		case r == '．':
			return '.'
		case r == ',' || r == '，' || r == ' ' || r == '　':
			return -1
		}
		return r
	}, hours)
	for _, unit := range []string{"時間", "hours", "hour", "hrs", "h"} {
		if x, ok := strings.CutSuffix(h, unit); ok {
			h = x
			break
		}
	}
	total := max(atoi(minutes, 0), 0)
	if strings.Contains(h, ".") {
		total = 0
	}
	// the comparison also turns away NaN, Inf and absurd numbers
	if n, err := strconv.ParseFloat(h, 64); err == nil && n > 0 && n < 1e6 {
		total += int(math.Round(n * 60))
	}
	return total
}

func (s *Server) memoSave(w http.ResponseWriter, r *http.Request, u *store.User) {
	m, err := s.Store.Metadata(r.Context(), r.PathValue("id"))
	if err != nil {
		s.errorPage(w, r, http.StatusNotFound, "error.not_found")
		return
	}
	switch err := s.saveMemo(r.Context(), u, m.ID, r.FormValue("memo")); {
	case errors.Is(err, errTooLong):
		setFlash(w, "error.too_long")
	case err != nil:
		s.serverError(w, r, err)
		return
	default:
		setFlash(w, "flash.saved")
	}
	back(w, r, "/item/"+m.ID)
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
		ManualMinutes:     minutesFromInput(r.FormValue("hours"), r.FormValue("minutes")),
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
	if _, err := s.addSeen(r.Context(), u, m, seenFromForm(r), media.InProgress, r.FormValue("dates") != "none"); err != nil {
		s.serverError(w, r, err)
		return
	}
	setFlash(w, "flash.saved")
	back(w, r, "/item/"+m.ID)
}

func (s *Server) seenUpdate(w http.ResponseWriter, r *http.Request, u *store.User) {
	old, err := s.Store.Seen(r.Context(), r.PathValue("id"))
	if err != nil || old.UserID != u.ID {
		s.errorPage(w, r, http.StatusNotFound, "error.not_found")
		return
	}
	x := seenFromForm(r)
	keepUnsent(&x, old, r.PostForm)
	if err := s.updateSeen(r.Context(), u, old, x, r.FormValue("progress") != ""); err != nil {
		s.serverError(w, r, err)
		return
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
	d := media.Details{Lot: lot, Title: r.FormValue("title"), Description: strings.TrimSpace(r.FormValue("description")),
		PublishYear: atoi(r.FormValue("publish_year"), 0), PublishDate: r.FormValue("publish_date"),
		Images: []string{r.FormValue("image")}, Genres: strings.Split(r.FormValue("genres"), ",")}
	for _, c := range strings.Split(r.FormValue("creators"), ",") {
		d.FreeCreators = append(d.FreeCreators, media.FreeCreator{Name: c})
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
	d, err := customDetails(d)
	if err != nil {
		key := "custom.title_required"
		if errors.Is(err, errTooLong) {
			key = "error.too_long"
		}
		w.WriteHeader(http.StatusBadRequest)
		s.render(w, r, "custom", map[string]any{"Lot": lot, "Error": key})
		return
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
func (s *Server) FillDetails(ctx context.Context, metadataID string) error {
	m, err := s.Store.Metadata(ctx, metadataID)
	if err != nil {
		return err
	}
	_, err = s.ensureDetails(ctx, m, false)
	return err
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
