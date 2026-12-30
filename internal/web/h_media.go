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
	"github.com/rurutheGeek/ikki/internal/i18n"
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
	var genres []store.Genre
	if k := media.KindOf(lot); k != nil && k.HasGenres {
		genres, _ = s.Store.LibraryGenres(r.Context(), u.ID, lot)
	}
	cols = slices.DeleteFunc(cols, func(c *store.Collection) bool { return !listFits(lot, c.System) })
	s.render(w, r, "media_list", map[string]any{"States": filterStates(lot), "Genres": genres, "CanSearch": lot.Own() || len(s.Registry.SourcesFor(lot)) > 0, "Lot": lot, "Items": items, "Total": total, "Page": pg,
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
	var plugin string // the one to allow for a source of its own kind
	if k := media.KindOf(lot); k != nil {
		plugin = k.Plugin
	}
	data := map[string]any{"Plugin": plugin, "Lot": lot, "Sources": sources, "Source": src, "Q": query, "Page": pg}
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
	cols = slices.DeleteFunc(cols, func(c *store.Collection) bool { return !listFits(m.Lot, c.System) })
	lists, _ := s.quickLists(ctx, u, m)
	marks, _ := s.Store.CardMarks(ctx, u.ID, m.ID)
	scale := u.Preferences.ReviewScale
	rating := ratingInputValue(scale, marks.Rating)
	s.render(w, r, "item", map[string]any{"M": m, "Genres": genres, "People": people, "Groups": groups,
		"Suggestions": s.cards(ctx, u, sugg), "History": history, "Reviews": listed, "ReviewOf": reviewOf, "Mine": mine,
		"Marks": marks, "Choices": quickRatings(scale, rating), "Rating": rating, "Lists": lists,
		"Collections": cols, "Memo": marks.Memo, "Avg": avg, "NRatings": nRatings,
		"CanEdit": canEdit(u, m), "InLibrary": s.Store.InLibrary(ctx, u.ID, m.ID), "FetchError": fetchErr, "Today": time.Now().Format("2006-01-02"),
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
	to := "/media/" + string(m.Lot)
	if _, ok := media.ParseLot(string(m.Lot)); !ok { // its plugin is gone
		to = "/"
	}
	http.Redirect(w, r, to, http.StatusSeeOther)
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

// seenFromForm reads an entry of the history. Fields of the kind that were not
// sent stay as in old.
func seenFromForm(r *http.Request, l media.Lot, old store.SeenExtra) store.Seen {
	r.ParseForm()
	return store.Seen{
		State:      media.SeenState(r.FormValue("state")),
		Progress:   atof(r.FormValue("progress")),
		StartedOn:  r.FormValue("started_on"),
		FinishedOn: r.FormValue("finished_on"),
		Extra: store.SeenExtra{
			Season: atoi(r.FormValue("season"), 0), Episode: atoi(r.FormValue("episode"), 0),
			Chapter: atof(r.FormValue("chapter")), Volume: atoi(r.FormValue("volume"), 0),
			PodcastEpisode: atoi(r.FormValue("podcast_episode"), 0), Platform: strings.TrimSpace(r.FormValue("platform")),
			Completion: r.FormValue("completion"), Fields: fieldsFromForm(r.Form, l, true, old.Fields),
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
	if _, err := s.addSeen(r.Context(), u, m, seenFromForm(r, m.Lot, store.SeenExtra{}), media.InProgress, r.FormValue("dates") != "none"); err != nil {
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
	m, err := s.Store.Metadata(r.Context(), old.MetadataID)
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	x := seenFromForm(r, m.Lot, old.Extra)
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
	s.showCustom(w, r, media.Details{Lot: lot}, nil, "")
}

// showCustom is the form of a work entered by hand: a new one, or edit.
func (s *Server) showCustom(w http.ResponseWriter, r *http.Request, d media.Details, edit *store.Metadata, problem string) {
	if problem != "" {
		w.WriteHeader(http.StatusBadRequest)
	}
	var genres []string
	for _, g := range d.Genres {
		if g = strings.TrimSpace(g); g != "" {
			genres = append(genres, i18n.Genre(s.lang(r), g))
		}
	}
	s.render(w, r, "custom", map[string]any{"Lot": d.Lot, "D": d, "Genres": strings.Join(genres, ", "), "Edit": edit, "Error": problem})
}

// customFromForm changes d to what the form says.
func (s *Server) customFromForm(r *http.Request, d media.Details) (media.Details, error) {
	r.ParseForm()
	d.Title, d.Description = r.FormValue("title"), strings.TrimSpace(r.FormValue("description"))
	d.PublishYear, d.PublishDate = atoi(r.FormValue("publish_year"), 0), r.FormValue("publish_date")
	d.Images = append([]string{r.FormValue("image")}, d.Images[min(len(d.Images), 1):]...)
	var genres []string
	for _, g := range strings.Split(r.FormValue("genres"), ",") {
		g = strings.TrimSpace(g)
		for _, was := range d.Genres { // shown in the language of the user, kept as it was
			if g != "" && i18n.Genre(s.lang(r), was) == g {
				g = was
			}
		}
		genres = append(genres, g)
	}
	d.Genres = genres
	var creators []media.FreeCreator
	for _, c := range strings.Split(r.FormValue("creators"), ",") {
		x := media.FreeCreator{Name: strings.TrimSpace(c)}
		if i := slices.IndexFunc(d.FreeCreators, func(o media.FreeCreator) bool { return o.Name == x.Name }); i >= 0 {
			x = d.FreeCreators[i]
		}
		creators = append(creators, x)
	}
	d.FreeCreators = creators
	sp := &d.Specifics
	sp.Fields = fieldsFromForm(r.Form, d.Lot, false, sp.Fields)
	if d.Lot.Own() {
		sp.Episodes = atoi(r.FormValue("episodes"), 0)
		sp.Chapters = atof(r.FormValue("chapters"))
		sp.Volumes = atoi(r.FormValue("volumes"), 0)
		sp.Pages = atoi(r.FormValue("pages"), 0)
		sp.Runtime = atoi(r.FormValue("runtime"), 0)
		sp.Platforms = nil
		for _, x := range strings.Split(r.FormValue("platforms"), ",") {
			if x = strings.TrimSpace(x); x != "" {
				sp.Platforms = append(sp.Platforms, x)
			}
		}
	}
	return customDetails(d)
}

func customProblem(err error) string {
	if errors.Is(err, errTooLong) {
		return "error.too_long"
	}
	return "custom.title_required"
}

func (s *Server) customPost(w http.ResponseWriter, r *http.Request, u *store.User) {
	lot, ok := s.lotFromPath(w, r)
	if !ok {
		return
	}
	d, err := s.customFromForm(r, media.Details{Lot: lot})
	if err != nil {
		s.showCustom(w, r, d, nil, customProblem(err))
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

// canEdit reports whether a work was entered by hand by u, or u is an administrator.
func canEdit(u *store.User, m *store.Metadata) bool {
	return m.Source == media.Custom && (m.CreatedByUserID == u.ID || u.IsAdmin())
}

// editable loads a work entered by hand for its form.
func (s *Server) editable(w http.ResponseWriter, r *http.Request, u *store.User) (*store.Metadata, media.Details, bool) {
	m, err := s.Store.Metadata(r.Context(), r.PathValue("id"))
	if err != nil || !canEdit(u, m) {
		s.errorPage(w, r, http.StatusNotFound, "error.not_found")
		return nil, media.Details{}, false
	}
	return m, s.detailsOf(r.Context(), m), true
}

// detailsOf is what is stored of a work entered by hand.
func (s *Server) detailsOf(ctx context.Context, m *store.Metadata) media.Details {
	d := media.Details{Lot: m.Lot, Source: media.Custom, Identifier: m.Identifier, Title: m.SourceTitle, OriginalTitle: m.OriginalTitle,
		Description: m.Description, PublishYear: m.PublishYear, PublishDate: m.PublishDate, Images: m.Images,
		FreeCreators: m.FreeCreators, Specifics: m.Specifics}
	gs, _ := s.Store.MetadataGenres(ctx, m.ID)
	for _, g := range gs {
		d.Genres = append(d.Genres, g.Name)
	}
	return d
}

func (s *Server) customEdit(w http.ResponseWriter, r *http.Request, u *store.User) {
	if m, d, ok := s.editable(w, r, u); ok {
		s.showCustom(w, r, d, m, "")
	}
}

func (s *Server) customEditPost(w http.ResponseWriter, r *http.Request, u *store.User) {
	m, d, ok := s.editable(w, r, u)
	if !ok {
		return
	}
	d, err := s.customFromForm(r, d)
	if err != nil {
		s.showCustom(w, r, d, m, customProblem(err))
		return
	}
	if _, err := s.Store.CreateCustom(r.Context(), m.CreatedByUserID, d); err != nil {
		s.serverError(w, r, err)
		return
	}
	setFlash(w, "flash.saved")
	http.Redirect(w, r, "/item/"+m.ID, http.StatusSeeOther)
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
