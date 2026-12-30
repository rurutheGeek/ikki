package web

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"math"
	"net/http"
	"strings"
	"time"

	"github.com/rurutheGeek/ikki/internal/i18n"
	"github.com/rurutheGeek/ikki/internal/media"
	"github.com/rurutheGeek/ikki/internal/store"
	"github.com/rurutheGeek/ikki/internal/transfer"
)

// JSON API under /api/v1. Authenticate with "Authorization: Bearer <token>"
// (create tokens in Settings → Sharing and API) or a browser session.
// docs/api.md lists every route; keep the two in step.

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	json.NewEncoder(w).Encode(v)
}

func apiErr(w http.ResponseWriter, code int, msg string) {
	writeJSON(w, code, map[string]string{"error": msg})
}

// apiFail answers with the status that fits an action's error.
func apiFail(w http.ResponseWriter, err error, what string) {
	switch {
	case errors.Is(err, errEmpty):
		apiErr(w, 400, what+" is required")
	case errors.Is(err, errTooLong):
		apiErr(w, 400, "text is too long")
	case errors.Is(err, errBadLot):
		apiErr(w, 400, "entity_lot must be metadata, metadata_group, person or collection")
	case errors.Is(err, media.ErrNotFound):
		apiErr(w, 404, "not found")
	case errors.Is(err, store.ErrNameTaken):
		apiErr(w, 409, "name is taken")
	case errors.Is(err, store.ErrSystemCollection):
		apiErr(w, 400, "built-in collections cannot be deleted")
	default:
		apiErr(w, 500, err.Error())
	}
}

// decode reads a JSON body. An empty body counts as {}.
func decode(w http.ResponseWriter, r *http.Request, v any) bool {
	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
	if err := json.NewDecoder(r.Body).Decode(v); err != nil && !errors.Is(err, io.EOF) {
		apiErr(w, 400, "bad json")
		return false
	}
	return true
}

// finite turns NaN and ±Inf into 0.
func finite(f float64) float64 {
	if math.IsNaN(f) || math.IsInf(f, 0) {
		return 0
	}
	return f
}

func pageOf(r *http.Request, def, most int) (limit, offset int) {
	q := r.URL.Query()
	return min(max(atoi(q.Get("limit"), def), 1), most), max(atoi(q.Get("offset"), 0), 0)
}

func (s *Server) apiRoutes(mux *http.ServeMux) {
	h := func(pattern string, fn func(http.ResponseWriter, *http.Request, *store.User)) {
		mux.HandleFunc(pattern, s.requireUser(fn))
	}
	// you and the people on this server
	h("GET /api/v1/me", s.apiMe)
	h("PATCH /api/v1/me", s.apiMeUpdate)
	h("GET /api/v1/users", s.apiUsers)
	h("GET /api/v1/users/{id}/ratings", s.apiUserRatings)
	h("GET /api/v1/users/{id}/following", s.apiFollowing)
	h("GET /api/v1/users/{id}/summary", s.apiUserSummary)
	h("GET /api/v1/dashboard", s.apiDashboard)
	h("GET /api/v1/source-keys", s.apiSourceKeys)
	h("PUT /api/v1/source-keys/{id}", s.apiSourceKeySave)
	h("DELETE /api/v1/source-keys/{id}", s.apiSourceKeyDelete)
	h("GET /api/v1/translation", s.apiTranslation)
	h("PATCH /api/v1/translation", s.apiTranslationUpdate)
	// works
	h("GET /api/v1/search", s.apiSearch)
	h("POST /api/v1/items", s.apiOpen)
	h("GET /api/v1/lots", s.apiLots)
	h("POST /api/v1/items/custom", s.apiCustomCreate)
	h("GET /api/v1/items/{id}", s.apiItem)
	h("PATCH /api/v1/items/{id}", s.apiCustomUpdate)
	h("DELETE /api/v1/items/{id}", s.apiItemDelete)
	h("POST /api/v1/items/{id}/refresh", s.apiRefresh)
	h("GET /api/v1/media", s.apiMedia)
	h("PUT /api/v1/items/{id}/memo", s.apiMemo)
	h("POST /api/v1/items/{id}/next", s.apiNext)
	// history
	h("POST /api/v1/items/{id}/seen", s.apiSeen)
	h("PATCH /api/v1/seen/{id}", s.apiSeenUpdate)
	h("DELETE /api/v1/seen/{id}", s.apiSeenDelete)
	// reviews and replies
	h("POST /api/v1/reviews", s.apiReview)
	h("GET /api/v1/reviews/{id}", s.apiReviewGet)
	h("DELETE /api/v1/reviews/{id}", s.apiReviewDelete)
	h("POST /api/v1/reviews/{id}/comments", s.apiCommentAdd)
	h("DELETE /api/v1/comments/{id}", s.apiCommentDelete)
	h("POST /api/v1/comments/{id}/like", s.apiCommentLike)
	h("GET /api/v1/activity", s.apiActivity)
	h("GET /api/v1/compare", s.apiCompare)
	h("GET /api/v1/notifications", s.apiNotifications)
	h("POST /api/v1/notifications/read", s.apiNotificationsRead)
	// collections
	h("GET /api/v1/collections", s.apiCollections)
	h("POST /api/v1/collections", s.apiCollectionSave)
	h("GET /api/v1/collections/{id}", s.apiCollection)
	h("PATCH /api/v1/collections/{id}", s.apiCollectionSave)
	h("DELETE /api/v1/collections/{id}", s.apiCollectionDelete)
	h("POST /api/v1/collections/{id}/items", s.apiCollectionAdd)
	h("DELETE /api/v1/collections/{id}/items", s.apiCollectionRemove)
	// browsing
	h("GET /api/v1/calendar", s.apiCalendar)
	h("GET /api/v1/statistics", s.apiStatistics)
	h("GET /api/v1/genres", s.apiGenres)
	h("GET /api/v1/genres/{id}", s.apiGenre)
	h("GET /api/v1/groups/{id}", s.apiGroup)
	h("GET /api/v1/people/{id}", s.apiPerson)
	h("PUT /api/v1/people/{id}/follow", s.apiFollow)
	h("DELETE /api/v1/people/{id}/follow", s.apiFollow)
	h("GET /api/v1/suggestions", s.apiSuggestions)
	// plugins
	h("GET /api/v1/plugins", s.apiPlugins)
	h("PATCH /api/v1/plugins/{id}", s.apiPluginUpdate)
	h("POST /api/v1/plugins/{id}/call/{method}", s.apiPluginCall)
	h("GET /api/v1/plugins/{id}/data", s.pluginData(s.apiPluginData))
	h("GET /api/v1/plugins/{id}/data/{key}", s.pluginData(s.apiPluginGet))
	h("PUT /api/v1/plugins/{id}/data/{key}", s.pluginData(s.apiPluginPut))
	h("DELETE /api/v1/plugins/{id}/data/{key}", s.pluginData(s.apiPluginDelete))
	// moving data in and out
	h("GET /api/v1/imports", s.apiImports)
	h("POST /api/v1/imports", s.apiImportStart)
	h("GET /api/v1/export", func(w http.ResponseWriter, r *http.Request, u *store.User) {
		w.Header().Set("Content-Type", "application/json")
		transfer.Export(r.Context(), s.Store, u.ID, w)
	})
}

// ---- shapes ----

type apiItem struct {
	ID               string              `json:"id"`
	Lot              media.Lot           `json:"lot"`
	Source           media.Source        `json:"source"`
	Identifier       string              `json:"identifier"`
	Title            string              `json:"title"`
	OriginalTitle    string              `json:"original_title,omitempty"`
	Image            string              `json:"image,omitempty"`
	Images           []string            `json:"images,omitempty"`
	PublishYear      int                 `json:"publish_year,omitempty"`
	PublishDate      string              `json:"publish_date,omitempty"`
	ProductionStatus string              `json:"production_status,omitempty"`
	Description      string              `json:"description,omitempty"`
	Creators         []media.FreeCreator `json:"creators,omitempty"`
	Specifics        media.Specifics     `json:"specifics"`
	SourceURL        string              `json:"source_url,omitempty"`
	IsPartial        bool                `json:"is_partial,omitempty"`
}

func toAPIItem(m *store.Metadata) apiItem {
	return apiItem{ID: m.ID, Lot: m.Lot, Source: m.Source, Identifier: m.Identifier, Title: m.Title, OriginalTitle: m.OriginalTitle,
		Image: m.Image(), Images: m.Images, PublishYear: m.PublishYear, PublishDate: m.PublishDate, ProductionStatus: m.ProductionStatus,
		Description: m.Description, Creators: m.FreeCreators, Specifics: m.Specifics, SourceURL: m.SourceURL, IsPartial: m.IsPartial}
}

func toAPIItems(ms []*store.Metadata) []apiItem {
	out := []apiItem{}
	for _, m := range ms {
		out = append(out, toAPIItem(m))
	}
	return out
}

type apiComment struct {
	ID        string `json:"id"`
	User      string `json:"user"`
	UserID    string `json:"user_id"`
	Text      string `json:"text"`
	PostedOn  string `json:"posted_on"`
	Likes     int    `json:"likes"`
	LikedByMe bool   `json:"liked_by_me"`
}

type apiReviewOut struct {
	ID         string                `json:"id"`
	User       string                `json:"user"`
	UserID     string                `json:"user_id"`
	EntityLot  string                `json:"entity_lot"`
	EntityID   string                `json:"entity_id"`
	Rating     *float64              `json:"rating"`
	Text       string                `json:"text,omitempty"`
	IsSpoiler  bool                  `json:"is_spoiler"`
	Visibility string                `json:"visibility"`
	Extra      store.ReviewExtra     `json:"extra"`
	PostedOn   string                `json:"posted_on"`
	UpdatedOn  string                `json:"updated_on,omitempty"`
	Comments   []apiComment          `json:"comments,omitempty"`
	Progress   *store.ReviewProgress `json:"progress,omitempty"`
}

func toAPIReview(r *store.Review) apiReviewOut {
	o := apiReviewOut{ID: r.ID, User: r.UserName, UserID: r.UserID, EntityLot: r.EntityLot, EntityID: r.EntityID, Rating: r.Rating,
		Text: r.Text, IsSpoiler: r.IsSpoiler, Visibility: r.Visibility, Extra: r.Extra, PostedOn: r.PostedOn, UpdatedOn: r.UpdatedOn, Progress: r.Progress}
	for _, c := range r.Comments {
		o.Comments = append(o.Comments, apiComment{ID: c.ID, User: c.UserName, UserID: c.UserID, Text: c.Text,
			PostedOn: c.PostedOn, Likes: c.Likes, LikedByMe: c.LikedByMe})
	}
	return o
}

func toAPIReviews(rs []*store.Review) []apiReviewOut {
	out := []apiReviewOut{}
	for _, r := range rs {
		out = append(out, toAPIReview(r))
	}
	return out
}

type apiCollectionOut struct {
	ID            string                   `json:"id"`
	Name          string                   `json:"name"`
	Description   string                   `json:"description,omitempty"`
	System        string                   `json:"system,omitempty"`
	Count         int                      `json:"count"`
	Owner         string                   `json:"owner"`
	OwnerID       string                   `json:"owner_id"`
	Collaborators []string                 `json:"collaborators"`
	Fields        []store.InformationField `json:"fields"`
}

func toAPICollection(c *store.Collection) apiCollectionOut {
	o := apiCollectionOut{ID: c.ID, Name: c.Name, Description: c.Description, System: c.System, Count: c.Count,
		Owner: c.OwnerName, OwnerID: c.UserID, Collaborators: c.Collaborators, Fields: c.Template}
	if o.Collaborators == nil {
		o.Collaborators = []string{}
	}
	if o.Fields == nil {
		o.Fields = []store.InformationField{}
	}
	return o
}

// ---- you and the people on this server ----

func (s *Server) apiMe(w http.ResponseWriter, r *http.Request, u *store.User) {
	writeJSON(w, 200, map[string]any{"id": u.ID, "name": u.Name, "admin": u.IsAdmin(), "preferences": u.Preferences,
		"lots": s.Registry.EnabledLots(), "sources": s.Registry.Sources()})
}

type apiField struct {
	Name    string     `json:"name"`
	Label   string     `json:"label"`
	Type    string     `json:"type"`
	Shared  bool       `json:"shared,omitempty"`
	Columns []apiField `json:"columns,omitempty"`
}

func toAPIFields(lang string, fs []media.KindField) []apiField {
	out := []apiField{}
	for _, f := range fs {
		x := apiField{Name: f.Name, Label: i18n.T(lang, f.Label), Type: f.Type, Shared: f.Shared}
		if len(f.Columns) > 0 {
			x.Columns = toAPIFields(lang, f.Columns)
		}
		out = append(out, x)
	}
	return out
}

// apiLots lists the kinds of works, ikki's own and those of plugins.
func (s *Server) apiLots(w http.ResponseWriter, r *http.Request, u *store.User) {
	lang := s.lang(r)
	out := []map[string]any{}
	for _, l := range media.AllLots() {
		x := map[string]any{"id": l, "name": lotName(lang, l), "enabled": u.Preferences.LotEnabled(l), "states": l.States(), "sources": append([]media.Source{}, s.Registry.SourcesFor(l)...)}
		if k := media.KindOf(l); k != nil {
			x["plugin"], x["parts"] = k.Plugin, append([]string{}, k.Parts...)
			x["fields"], x["entry_fields"] = toAPIFields(lang, k.Fields), toAPIFields(lang, k.EntryFields)
		}
		out = append(out, x)
	}
	writeJSON(w, 200, out)
}

// apiMeUpdate changes your name and preferences. Only the fields sent change.
func (s *Server) apiMeUpdate(w http.ResponseWriter, r *http.Request, u *store.User) {
	var in struct {
		Name        *string `json:"name"`
		Preferences *struct {
			Language          *string                  `json:"language"`
			ColorScheme       *string                  `json:"color_scheme"`
			ReviewScale       *store.ReviewScale       `json:"review_scale"`
			DefaultVisibility *string                  `json:"default_visibility"`
			ShowSpoilers      *bool                    `json:"show_spoilers"`
			DisableNSFW       *bool                    `json:"disable_nsfw"`
			DisabledLots      *[]media.Lot             `json:"disabled_lots"`
			HiddenMenu        *[]string                `json:"hidden_menu"`
			Notifications     *store.NotificationPrefs `json:"notifications"`
		} `json:"preferences"`
	}
	if !decode(w, r, &in) {
		return
	}
	ctx := r.Context()
	if in.Name != nil {
		name := strings.TrimSpace(*in.Name)
		if name == "" || len([]rune(name)) > maxNameLen {
			apiErr(w, 400, "name must be 1 to 64 characters")
			return
		}
		if err := s.Store.SetUserName(ctx, u.ID, name); err != nil {
			apiFail(w, err, "name")
			return
		}
	}
	if p := in.Preferences; p != nil {
		pr := u.Preferences
		if p.Language != nil {
			pr.Language = i18n.Normalize(*p.Language, s.Cfg.DefaultLang)
		}
		if p.ColorScheme != nil {
			switch *p.ColorScheme {
			case "light", "dark", "auto":
				pr.ColorScheme = *p.ColorScheme
			default:
				apiErr(w, 400, "color_scheme must be light, dark or auto")
				return
			}
		}
		if p.ReviewScale != nil {
			switch *p.ReviewScale {
			case store.OutOfFive, store.OutOfTen, store.OutOfHundred, store.ThreePointSmiley:
				pr.ReviewScale = *p.ReviewScale
			default:
				apiErr(w, 400, "unknown review_scale")
				return
			}
		}
		if p.DefaultVisibility != nil {
			if *p.DefaultVisibility == "private" {
				pr.DefaultVisibility = "private"
			} else {
				pr.DefaultVisibility = "public"
			}
		}
		if p.ShowSpoilers != nil {
			pr.ShowSpoilers = *p.ShowSpoilers
		}
		if p.DisableNSFW != nil {
			pr.DisableNSFW = *p.DisableNSFW
		}
		if p.DisabledLots != nil {
			pr.DisabledLots = nil
			for _, l := range *p.DisabledLots {
				if _, ok := media.ParseLot(string(l)); ok {
					pr.DisabledLots = append(pr.DisabledLots, l)
				}
			}
		}
		if p.HiddenMenu != nil {
			// keep only known entries: those not among the ones left visible
			pr.HiddenMenu = hiddenMenu(hiddenMenu(*p.HiddenMenu))
		}
		if p.Notifications != nil {
			pr.Notifications = *p.Notifications
		}
		if err := s.Store.SetPreferences(ctx, u.ID, pr); err != nil {
			apiFail(w, err, "preferences")
			return
		}
	}
	nu, err := s.Store.User(ctx, u.ID)
	if err != nil {
		apiFail(w, err, "user")
		return
	}
	s.apiMe(w, r, nu)
}

// apiUsers lists the people on this server (names only), e.g. for /compare.
func (s *Server) apiUsers(w http.ResponseWriter, r *http.Request, u *store.User) {
	users, err := s.Store.Users(r.Context())
	if err != nil {
		apiFail(w, err, "users")
		return
	}
	out := []map[string]string{}
	for _, x := range users {
		out = append(out, map[string]string{"id": x.ID, "name": x.Name})
	}
	writeJSON(w, 200, out)
}

// apiUserRatings lists the works somebody reviewed, as far as the caller may see.
func (s *Server) apiUserRatings(w http.ResponseWriter, r *http.Request, u *store.User) {
	ctx, q := r.Context(), r.URL.Query()
	who, err := s.Store.User(ctx, r.PathValue("id"))
	if err != nil {
		apiErr(w, 404, "not found")
		return
	}
	lot, ok := media.ParseLot(q.Get("lot"))
	if !ok && q.Get("lot") != "" {
		apiErr(w, 400, "unknown lot")
		return
	}
	limit, offset := pageOf(r, 50, 500)
	works, total, err := s.Store.RatedWorks(ctx, u.ID, who.ID, store.RatedFilter{ReviewFilter: store.ReviewFilter{Lot: lot, Unrecorded: q.Get("unrecorded") == "true",
		Stars: q.Get("stars"), Genre: q.Get("genre"), Query: q.Get("q"), Sort: q.Get("sort")}, Limit: limit, Offset: offset})
	if err != nil {
		apiFail(w, err, "ratings")
		return
	}
	out := []map[string]any{}
	for _, x := range works {
		out = append(out, map[string]any{"item": toAPIItem(x.Metadata), "rating": x.Rating, "posted_on": x.PostedOn})
	}
	writeJSON(w, 200, map[string]any{"total": total, "items": out})
}

func (s *Server) apiUserSummary(w http.ResponseWriter, r *http.Request, u *store.User) {
	ctx := r.Context()
	who, err := s.Store.User(ctx, r.PathValue("id"))
	if err != nil {
		apiErr(w, 404, "not found")
		return
	}
	sum, err := s.Store.ReviewSummary(ctx, u.ID, who.ID)
	if err != nil {
		apiFail(w, err, "summary")
		return
	}
	lots := sum.ByLot
	if lots == nil {
		lots = []store.LotCount{}
	}
	writeJSON(w, 200, map[string]any{"id": who.ID, "name": who.Name, "works": sum.Works, "rated": sum.Rated, "average": sum.Average,
		"stars": sum.Stars, "reviews": sum.Texts, "kinds": lots})
}

func apiUserMedia(xs []store.UserMediaItem) []map[string]any {
	out := []map[string]any{}
	for _, it := range xs {
		x := map[string]any{"item": toAPIItem(it.Metadata), "state": it.State, "progress": it.Progress,
			"times_seen": it.TimesSeen, "rating": it.Rating, "last_seen": it.LastSeen}
		if len(it.Metadata.Others) > 0 {
			x["others"] = it.Metadata.Others
		}
		if it.Memo != "" {
			x["memo"] = it.Memo
		}
		if len(it.Lists) > 0 {
			cs := []map[string]string{}
			for _, c := range it.Lists {
				cs = append(cs, map[string]string{"id": c.ID, "name": c.Name})
			}
			x["collections"] = cs
		}
		out = append(out, x)
	}
	return out
}

func (s *Server) apiDashboard(w http.ResponseWriter, r *http.Request, u *store.User) {
	ctx := r.Context()
	inProg, _ := s.Store.InProgress(ctx, u.ID, 50)
	s.Store.AddMemos(ctx, u.ID, inProg)
	s.addOthers(ctx, u, inProg)
	upcoming, _ := s.Store.Upcoming(ctx, u.ID, 50)
	sums, _ := s.Store.Summaries(ctx, u.ID)
	up := []map[string]any{}
	for _, x := range upcoming {
		up = append(up, map[string]any{"item": toAPIItem(x.Metadata), "date": x.Date, "extra": x.Extra})
	}
	sm := []map[string]any{}
	for _, x := range sums {
		sm = append(sm, map[string]any{"lot": x.Lot, "count": x.Count, "completed": x.Completed, "minutes": x.Minutes})
	}
	writeJSON(w, 200, map[string]any{"in_progress": apiUserMedia(inProg), "upcoming": up, "summaries": sm})
}

// ---- works ----

func (s *Server) apiSearch(w http.ResponseWriter, r *http.Request, u *store.User) {
	q := r.URL.Query()
	lot, ok := media.ParseLot(q.Get("lot"))
	if !ok {
		apiErr(w, 400, "lot is required")
		return
	}
	src := media.Source(q.Get("source"))
	if src == "" {
		if ss := s.Registry.SourcesFor(lot); len(ss) > 0 {
			src = ss[0]
		}
	}
	p, ok := s.Registry.Get(src)
	if !ok {
		apiErr(w, 400, "source not available")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
	defer cancel()
	res, err := p.Search(ctx, lot, q.Get("q"), min(max(atoi(q.Get("page"), 1), 1), maxSearchPage))
	if err != nil {
		apiErr(w, 502, err.Error())
		return
	}
	for i := range res.Items {
		res.Items[i].Lot, res.Items[i].Source = lot, src
	}
	writeJSON(w, 200, res)
}

func (s *Server) apiOpen(w http.ResponseWriter, r *http.Request, u *store.User) {
	var in media.SearchItem
	if !decode(w, r, &in) {
		return
	}
	if in.Identifier == "" || in.Source == "" {
		apiErr(w, 400, "lot, source and identifier are required")
		return
	}
	if _, ok := media.ParseLot(string(in.Lot)); !ok {
		apiErr(w, 400, "unknown lot")
		return
	}
	if in.Source == media.Custom {
		apiErr(w, 400, "use POST /items/custom for works entered by hand")
		return
	}
	if in.Title == "" {
		in.Title = in.Identifier
	}
	id, err := s.Store.EnsurePartial(r.Context(), in)
	if err != nil {
		apiFail(w, err, "item")
		return
	}
	s.Store.TouchUserEntity(r.Context(), u.ID, "metadata", id)
	m, _ := s.Store.Metadata(r.Context(), id)
	if m2, err := s.ensureDetails(r.Context(), m, false); err == nil {
		m = m2
	}
	writeJSON(w, 200, toAPIItem(m))
}

// apiCustomIn is a work entered by hand. Pointer fields are optional so the
// same shape serves create and partial update.
type apiCustomIn struct {
	Lot           media.Lot            `json:"lot"`
	Title         *string              `json:"title"`
	OriginalTitle *string              `json:"original_title"`
	Description   *string              `json:"description"`
	PublishYear   *int                 `json:"publish_year"`
	PublishDate   *string              `json:"publish_date"`
	Images        *[]string            `json:"images"`
	Genres        *[]string            `json:"genres"`
	Creators      *[]media.FreeCreator `json:"creators"`
	Specifics     *media.Specifics     `json:"specifics"`
}

func (in apiCustomIn) apply(d *media.Details) {
	if in.Title != nil {
		d.Title = *in.Title
	}
	if in.OriginalTitle != nil {
		d.OriginalTitle = strings.TrimSpace(*in.OriginalTitle)
	}
	if in.Description != nil {
		d.Description = strings.TrimSpace(*in.Description)
	}
	if in.PublishYear != nil {
		d.PublishYear = *in.PublishYear
	}
	if in.PublishDate != nil {
		d.PublishDate = *in.PublishDate
	}
	if in.Images != nil {
		d.Images = *in.Images
	}
	if in.Genres != nil {
		d.Genres = *in.Genres
	}
	if in.Creators != nil {
		d.FreeCreators = *in.Creators
	}
	if in.Specifics != nil {
		d.Specifics = *in.Specifics
	}
}

func (s *Server) apiCustomCreate(w http.ResponseWriter, r *http.Request, u *store.User) {
	var in apiCustomIn
	if !decode(w, r, &in) {
		return
	}
	if _, ok := media.ParseLot(string(in.Lot)); !ok {
		apiErr(w, 400, "unknown lot")
		return
	}
	d := media.Details{Lot: in.Lot}
	in.apply(&d)
	d, err := customDetails(d)
	if err != nil {
		apiFail(w, err, "title")
		return
	}
	id, err := s.Store.CreateCustom(r.Context(), u.ID, d)
	if err != nil {
		apiFail(w, err, "item")
		return
	}
	s.Store.TouchUserEntity(r.Context(), u.ID, "metadata", id)
	m, err := s.Store.Metadata(r.Context(), id)
	if err != nil {
		apiFail(w, err, "item")
		return
	}
	writeJSON(w, 201, toAPIItem(m))
}

// apiCustomUpdate edits a work entered by hand. Only the person who made it
// (or an admin) may; works from a source are refreshed instead.
func (s *Server) apiCustomUpdate(w http.ResponseWriter, r *http.Request, u *store.User) {
	ctx := r.Context()
	m, err := s.Store.Metadata(ctx, r.PathValue("id"))
	if err != nil {
		apiErr(w, 404, "not found")
		return
	}
	if m.Source != media.Custom {
		apiErr(w, 400, "only works entered by hand can be edited; use /refresh for the rest")
		return
	}
	if !canEdit(u, m) {
		apiErr(w, 403, "only the person who made this work can edit it")
		return
	}
	var in apiCustomIn
	if !decode(w, r, &in) {
		return
	}
	d := s.detailsOf(ctx, m)
	in.apply(&d)
	d, err = customDetails(d)
	if err != nil {
		apiFail(w, err, "title")
		return
	}
	if _, err := s.Store.CreateCustom(ctx, m.CreatedByUserID, d); err != nil {
		apiFail(w, err, "item")
		return
	}
	m, _ = s.Store.Metadata(ctx, m.ID)
	writeJSON(w, 200, toAPIItem(m))
}

func (s *Server) apiRefresh(w http.ResponseWriter, r *http.Request, u *store.User) {
	m, err := s.Store.Metadata(r.Context(), r.PathValue("id"))
	if err != nil {
		apiErr(w, 404, "not found")
		return
	}
	m, err = s.ensureDetails(r.Context(), m, true)
	if err != nil {
		apiErr(w, 502, err.Error())
		return
	}
	writeJSON(w, 200, toAPIItem(m))
}

// apiItemDelete takes a work out of the user's own library.
func (s *Server) apiItemDelete(w http.ResponseWriter, r *http.Request, u *store.User) {
	if err := s.Store.ForgetMetadata(r.Context(), u.ID, r.PathValue("id")); err != nil {
		apiFail(w, err, "item")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) apiItem(w http.ResponseWriter, r *http.Request, u *store.User) {
	ctx := r.Context()
	m, err := s.Store.Metadata(ctx, r.PathValue("id"))
	if err != nil {
		apiErr(w, 404, "not found")
		return
	}
	if m2, err := s.ensureDetails(ctx, m, false); err == nil {
		m = m2
	}
	hist, _ := s.Store.History(ctx, u.ID, m.ID)
	if hist == nil {
		hist = []*store.Seen{}
	}
	revs, _ := s.Store.EntityReviews(ctx, u.ID, "metadata", m.ID)
	genres, _ := s.Store.MetadataGenres(ctx, m.ID)
	people, _ := s.Store.MetadataPeople(ctx, m.ID)
	groups, _ := s.Store.MetadataGroups(ctx, m.ID)
	sugg, _ := s.Store.Suggestions(ctx, m.ID)
	inCols, _ := s.Store.EntityCollections(ctx, u.ID, "metadata", m.ID)
	avg, n := s.Store.AverageRating(ctx, u.ID, "metadata", m.ID)
	gs := []map[string]string{}
	for _, g := range genres {
		gs = append(gs, map[string]string{"id": g.ID, "name": g.Name})
	}
	ps := []map[string]string{}
	for _, p := range people {
		ps = append(ps, map[string]string{"id": p.PersonID, "name": p.Name, "role": p.Role, "character": p.Character})
	}
	grs := []map[string]any{}
	for _, g := range groups {
		grs = append(grs, map[string]any{"id": g.ID, "title": g.Title, "part": g.Part})
	}
	cs := []map[string]string{}
	for _, c := range inCols {
		cs = append(cs, map[string]string{"id": c.ID, "name": c.Name})
	}
	var average any
	if n > 0 {
		average = avg
	}
	writeJSON(w, 200, map[string]any{"item": toAPIItem(m), "history": hist, "reviews": toAPIReviews(revs),
		"genres": gs, "people": ps, "groups": grs, "suggestions": toAPIItems(sugg), "collections": cs,
		"memo": s.Store.Memo(ctx, u.ID, m.ID), "average_rating": average, "ratings": n, "translations": s.translations(ctx, m)})
}

func (s *Server) apiMedia(w http.ResponseWriter, r *http.Request, u *store.User) {
	q := r.URL.Query()
	lot, ok := media.ParseLot(q.Get("lot"))
	if !ok && q.Get("lot") != "" {
		apiErr(w, 400, "unknown lot")
		return
	}
	limit, offset := pageOf(r, 50, 500)
	items, total, err := s.Store.UserMedia(r.Context(), u.ID, store.ListFilter{Lot: lot, Query: q.Get("q"), State: q.Get("state"),
		Sort: q.Get("sort"), Desc: q.Get("order") != "asc", Limit: limit, Offset: offset})
	if err != nil {
		apiFail(w, err, "media")
		return
	}
	s.Store.AddMemos(r.Context(), u.ID, items)
	s.addOthers(r.Context(), u, items)
	writeJSON(w, 200, map[string]any{"total": total, "items": apiUserMedia(items)})
}

// ---- history ----

type apiSeenIn struct {
	State         media.SeenState `json:"state"`
	Progress      *float64        `json:"progress"`
	StartedOn     string          `json:"started_on"`
	FinishedOn    string          `json:"finished_on"`
	Extra         store.SeenExtra `json:"extra"`
	Minutes       int             `json:"manual_time_spent_minutes"`
	ProviderOn    string          `json:"provider_watched_on"`
	FillDates     bool            `json:"fill_dates"`
	progressGiven bool
}

func (in *apiSeenIn) seen() store.Seen {
	x := store.Seen{State: in.State, StartedOn: in.StartedOn, FinishedOn: in.FinishedOn, Extra: in.Extra,
		ManualMinutes: in.Minutes, ProviderWatchedOn: strings.TrimSpace(in.ProviderOn)}
	if in.Progress != nil {
		x.Progress = finite(*in.Progress)
		in.progressGiven = true
	}
	x.Extra.Chapter = finite(x.Extra.Chapter)
	return x
}

func (s *Server) apiSeen(w http.ResponseWriter, r *http.Request, u *store.User) {
	m, err := s.Store.Metadata(r.Context(), r.PathValue("id"))
	if err != nil {
		apiErr(w, 404, "not found")
		return
	}
	var in apiSeenIn
	if !decode(w, r, &in) {
		return
	}
	id, err := s.addSeen(r.Context(), u, m, in.seen(), media.Completed, in.FillDates)
	if err != nil {
		apiFail(w, err, "history")
		return
	}
	writeJSON(w, 200, map[string]string{"id": id})
}

func (s *Server) apiSeenUpdate(w http.ResponseWriter, r *http.Request, u *store.User) {
	old, err := s.Store.Seen(r.Context(), r.PathValue("id"))
	if err != nil || old.UserID != u.ID {
		apiErr(w, 404, "not found")
		return
	}
	// a PATCH leaves out what it does not change
	in := apiSeenIn{Extra: old.Extra, Minutes: old.ManualMinutes, ProviderOn: old.ProviderWatchedOn}
	if !decode(w, r, &in) {
		return
	}
	x := in.seen()
	if err := s.updateSeen(r.Context(), u, old, x, in.progressGiven); err != nil {
		apiFail(w, err, "history")
		return
	}
	nx, _ := s.Store.Seen(r.Context(), old.ID)
	writeJSON(w, 200, nx)
}

func (s *Server) apiSeenDelete(w http.ResponseWriter, r *http.Request, u *store.User) {
	old, err := s.Store.Seen(r.Context(), r.PathValue("id"))
	if err != nil || old.UserID != u.ID {
		apiErr(w, 404, "not found")
		return
	}
	if err := s.Store.DeleteSeen(r.Context(), u.ID, old.ID); err != nil {
		apiFail(w, err, "history")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// apiNext moves on by one episode, chapter or volume and answers the entry.
func (s *Server) apiNext(w http.ResponseWriter, r *http.Request, u *store.User) {
	ctx := r.Context()
	m, err := s.Store.Metadata(ctx, r.PathValue("id"))
	if err != nil {
		apiErr(w, 404, "not found")
		return
	}
	in := struct {
		Counter string `json:"counter"`
	}{}
	if r.ContentLength != 0 && !decode(w, r, &in) {
		return
	}
	if old := s.Store.LatestSeen(ctx, u.ID, m.ID); old != nil && old.State == media.Completed {
		apiErr(w, 409, "already completed")
		return
	}
	if _, err := s.quickNext(ctx, u, m, in.Counter); errors.Is(err, errEmpty) {
		apiErr(w, 400, "this work has no such counter")
		return
	} else if err != nil {
		apiFail(w, err, "history")
		return
	}
	writeJSON(w, 200, s.Store.LatestSeen(ctx, u.ID, m.ID))
}

// apiMemo replaces the caller's private note about a work ("" removes it).
func (s *Server) apiMemo(w http.ResponseWriter, r *http.Request, u *store.User) {
	m, err := s.Store.Metadata(r.Context(), r.PathValue("id"))
	if err != nil {
		apiErr(w, 404, "not found")
		return
	}
	var in struct {
		Text *string `json:"text"`
	}
	if !decode(w, r, &in) {
		return
	}
	if in.Text == nil {
		apiErr(w, 400, "text is required")
		return
	}
	if err := s.saveMemo(r.Context(), u, m.ID, *in.Text); err != nil {
		apiFail(w, err, "memo")
		return
	}
	writeJSON(w, 200, map[string]string{"memo": s.Store.Memo(r.Context(), u.ID, m.ID)})
}

// ---- reviews and replies ----

func (s *Server) apiReview(w http.ResponseWriter, r *http.Request, u *store.User) {
	var in struct {
		ID         string            `json:"id"`
		EntityLot  string            `json:"entity_lot"`
		EntityID   string            `json:"entity_id"`
		Rating     *float64          `json:"rating"` // 0..100
		Text       string            `json:"text"`
		IsSpoiler  bool              `json:"is_spoiler"`
		Visibility string            `json:"visibility"`
		Extra      store.ReviewExtra `json:"extra"`
	}
	if !decode(w, r, &in) {
		return
	}
	if in.Rating != nil {
		v := min(max(finite(*in.Rating), 0), 100)
		in.Rating = &v
	}
	if in.Visibility == "" {
		in.Visibility = u.Preferences.DefaultVisibility
	}
	id, err := s.saveReview(r.Context(), u, store.Review{ID: in.ID, EntityLot: in.EntityLot, EntityID: in.EntityID,
		Rating: in.Rating, Text: in.Text, IsSpoiler: in.IsSpoiler, Visibility: in.Visibility, Extra: in.Extra})
	if err != nil {
		apiFail(w, err, "entity_id and a rating or text")
		return
	}
	writeJSON(w, 200, map[string]string{"id": id})
}

func (s *Server) apiReviewGet(w http.ResponseWriter, r *http.Request, u *store.User) {
	rv, err := s.Store.Review(r.Context(), r.PathValue("id"))
	if err != nil || !rv.CanSee(u.ID) {
		apiErr(w, 404, "not found")
		return
	}
	// Review() leaves the replies out; the entity's list has them with likes.
	if all, err := s.Store.EntityReviews(r.Context(), u.ID, rv.EntityLot, rv.EntityID); err == nil {
		for _, x := range all {
			if x.ID == rv.ID {
				rv = x
			}
		}
	}
	writeJSON(w, 200, toAPIReview(rv))
}

func (s *Server) apiReviewDelete(w http.ResponseWriter, r *http.Request, u *store.User) {
	rv, err := s.Store.Review(r.Context(), r.PathValue("id"))
	if err != nil || rv.UserID != u.ID {
		apiErr(w, 404, "not found")
		return
	}
	if err := s.Store.DeleteReview(r.Context(), u.ID, rv.ID); err != nil {
		apiFail(w, err, "review")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) apiCommentAdd(w http.ResponseWriter, r *http.Request, u *store.User) {
	rv, err := s.Store.Review(r.Context(), r.PathValue("id"))
	if err != nil || !rv.CanSee(u.ID) {
		apiErr(w, 404, "not found")
		return
	}
	var in struct {
		Text string `json:"text"`
	}
	if !decode(w, r, &in) {
		return
	}
	id, err := s.addComment(r.Context(), u, rv, in.Text)
	if err != nil {
		apiFail(w, err, "text")
		return
	}
	writeJSON(w, 200, map[string]string{"id": id})
}

func (s *Server) apiCommentDelete(w http.ResponseWriter, r *http.Request, u *store.User) {
	var n int
	s.Store.DB.QueryRowContext(r.Context(), `SELECT count(*) FROM review_comment WHERE id = ? AND user_id = ?`, r.PathValue("id"), u.ID).Scan(&n)
	if n == 0 {
		apiErr(w, 404, "not found")
		return
	}
	if err := s.Store.DeleteComment(r.Context(), u.ID, r.PathValue("id")); err != nil {
		apiFail(w, err, "comment")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// apiCommentLike turns your like on a reply on or off and returns the result.
func (s *Server) apiCommentLike(w http.ResponseWriter, r *http.Request, u *store.User) {
	ctx, id := r.Context(), r.PathValue("id")
	visible := func() bool {
		var n int
		s.Store.DB.QueryRowContext(ctx, `SELECT count(*) FROM review_comment c JOIN review r ON r.id = c.review_id
			WHERE c.id = ? AND (r.user_id = ? OR r.visibility = 'public')`, id, u.ID).Scan(&n)
		return n > 0
	}
	if !visible() {
		apiErr(w, 404, "not found")
		return
	}
	if err := s.Store.ToggleCommentLike(ctx, u.ID, id); err != nil {
		apiFail(w, err, "like")
		return
	}
	var liked, likes int
	s.Store.DB.QueryRowContext(ctx, `SELECT count(*) FROM review_comment_like WHERE comment_id = ? AND user_id = ?`, id, u.ID).Scan(&liked)
	s.Store.DB.QueryRowContext(ctx, `SELECT count(*) FROM review_comment_like WHERE comment_id = ?`, id).Scan(&likes)
	writeJSON(w, 200, map[string]any{"liked": liked > 0, "likes": likes})
}

func (s *Server) apiActivity(w http.ResponseWriter, r *http.Request, u *store.User) {
	limit, offset := pageOf(r, 30, 200)
	feed, err := s.Store.RecentReviews(r.Context(), u.ID, store.FeedFilter{UserID: r.URL.Query().Get("user"), Limit: limit, Offset: offset})
	if err != nil {
		apiFail(w, err, "activity")
		return
	}
	out := []map[string]any{}
	for _, a := range feed {
		out = append(out, map[string]any{"item": toAPIItem(a.Metadata), "review": toAPIReview(a.Review)})
	}
	writeJSON(w, 200, out)
}

// apiCompare lists works you both rated, largest difference first.
func (s *Server) apiCompare(w http.ResponseWriter, r *http.Request, u *store.User) {
	other := r.URL.Query().Get("user")
	if other == "" || other == u.ID {
		apiErr(w, 400, "user (another person's id from /users) is required")
		return
	}
	if _, err := s.Store.User(r.Context(), other); err != nil {
		apiErr(w, 404, "not found")
		return
	}
	limit, _ := pageOf(r, 100, 500)
	diffs, err := s.Store.RatingDifferences(r.Context(), u.ID, other, limit)
	if err != nil {
		apiFail(w, err, "compare")
		return
	}
	out := []map[string]any{}
	for _, d := range diffs {
		out = append(out, map[string]any{"item": toAPIItem(d.Metadata), "mine": d.A, "theirs": d.B, "difference": d.Diff})
	}
	writeJSON(w, 200, out)
}

// ---- collections ----

func (s *Server) apiCollections(w http.ResponseWriter, r *http.Request, u *store.User) {
	cols, err := s.Store.Collections(r.Context(), u.ID)
	if err != nil {
		apiFail(w, err, "collections")
		return
	}
	out := []apiCollectionOut{}
	for _, c := range cols {
		out = append(out, toAPICollection(c))
	}
	writeJSON(w, 200, out)
}

// apiCollectionSave creates (POST /collections) or changes (PATCH
// /collections/{id}) a collection. On change, only the fields sent change.
func (s *Server) apiCollectionSave(w http.ResponseWriter, r *http.Request, u *store.User) {
	var in struct {
		Name          *string                   `json:"name"`
		Description   *string                   `json:"description"`
		Collaborators *[]string                 `json:"collaborators"`
		Fields        *[]store.InformationField `json:"fields"`
	}
	if !decode(w, r, &in) {
		return
	}
	var c store.Collection
	if id := r.PathValue("id"); id != "" {
		old, err := s.Store.Collection(r.Context(), id)
		if err != nil || old.UserID != u.ID {
			apiErr(w, 404, "not found")
			return
		}
		c = *old
	}
	if in.Name != nil {
		c.Name = *in.Name
	}
	if in.Description != nil {
		c.Description = *in.Description
	}
	if in.Collaborators != nil {
		c.Collaborators = *in.Collaborators
	}
	if in.Fields != nil {
		c.Template = nil
		for _, f := range *in.Fields {
			if f.Name = strings.TrimSpace(f.Name); f.Name == "" {
				continue
			}
			switch f.Type {
			case "string", "number", "date", "boolean":
			default:
				f.Type = "string"
			}
			c.Template = append(c.Template, f)
		}
	}
	id, err := s.saveCollection(r.Context(), u, c)
	if err != nil {
		apiFail(w, err, "name")
		return
	}
	nc, err := s.Store.Collection(r.Context(), id)
	if err != nil {
		apiFail(w, err, "collection")
		return
	}
	code := 200
	if r.Method == http.MethodPost {
		code = 201
	}
	writeJSON(w, code, toAPICollection(nc))
}

func (s *Server) apiCollection(w http.ResponseWriter, r *http.Request, u *store.User) {
	c, err := s.Store.Collection(r.Context(), r.PathValue("id"))
	if err != nil || !c.CanEdit(u.ID) {
		apiErr(w, 404, "not found")
		return
	}
	limit, offset := pageOf(r, 50, 500)
	entries, total, err := s.Store.CollectionEntries(r.Context(), c.ID, limit, offset)
	if err != nil {
		apiFail(w, err, "collection")
		return
	}
	items := []map[string]any{}
	for _, e := range entries {
		row := map[string]any{"entity_lot": e.EntityLot, "entity_id": e.EntityID, "information": e.Information,
			"added_by": e.AddedBy, "added_on": e.CreatedOn}
		if card := s.cardFor(r.Context(), e.EntityLot, e.EntityID); card != nil {
			row["title"], row["image"] = card.Title, card.Image
		}
		items = append(items, row)
	}
	writeJSON(w, 200, map[string]any{"collection": toAPICollection(c), "total": total, "items": items})
}

func (s *Server) apiCollectionDelete(w http.ResponseWriter, r *http.Request, u *store.User) {
	if err := s.Store.DeleteCollection(r.Context(), u.ID, r.PathValue("id")); err != nil {
		apiFail(w, err, "collection")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) apiCollectionAdd(w http.ResponseWriter, r *http.Request, u *store.User) {
	c, err := s.Store.Collection(r.Context(), r.PathValue("id"))
	if err != nil || !c.CanEdit(u.ID) {
		apiErr(w, 404, "not found")
		return
	}
	var in struct {
		EntityLot   string            `json:"entity_lot"`
		EntityID    string            `json:"entity_id"`
		Information map[string]string `json:"information"`
	}
	if !decode(w, r, &in) {
		return
	}
	if err := s.addToCollection(r.Context(), u, c, strings.TrimSpace(in.EntityLot), in.EntityID, in.Information); err != nil {
		apiFail(w, err, "entity_id")
		return
	}
	writeJSON(w, 200, map[string]bool{"ok": true})
}

// apiCollectionRemove takes ?entity_lot=metadata&entity_id=... (DELETE has no body).
func (s *Server) apiCollectionRemove(w http.ResponseWriter, r *http.Request, u *store.User) {
	c, err := s.Store.Collection(r.Context(), r.PathValue("id"))
	if err != nil || !c.CanEdit(u.ID) {
		apiErr(w, 404, "not found")
		return
	}
	q := r.URL.Query()
	lot := q.Get("entity_lot")
	if lot == "" {
		lot = "metadata"
	}
	if q.Get("entity_id") == "" {
		apiErr(w, 400, "entity_id is required")
		return
	}
	if err := s.Store.RemoveFromCollection(r.Context(), c.ID, lot, q.Get("entity_id")); err != nil {
		apiFail(w, err, "collection")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// ---- browsing ----

// apiCalendar lists releases of works you track between from and to
// (YYYY-MM-DD; default: today and the next 30 days).
func (s *Server) apiCalendar(w http.ResponseWriter, r *http.Request, u *store.User) {
	q := r.URL.Query()
	from, to := q.Get("from"), q.Get("to")
	if _, err := time.Parse("2006-01-02", from); err != nil {
		from = time.Now().Format("2006-01-02")
	}
	if _, err := time.Parse("2006-01-02", to); err != nil {
		f, _ := time.Parse("2006-01-02", from)
		to = f.AddDate(0, 0, 30).Format("2006-01-02")
	}
	events, err := s.Store.Calendar(r.Context(), u.ID, from, to)
	if err != nil {
		apiFail(w, err, "calendar")
		return
	}
	out := []map[string]any{}
	for _, e := range events {
		out = append(out, map[string]any{"date": e.Date, "item": toAPIItem(e.Metadata), "extra": e.Extra})
	}
	writeJSON(w, 200, out)
}

func (s *Server) apiStatistics(w http.ResponseWriter, r *http.Request, u *store.User) {
	q := r.URL.Query()
	st, err := s.Store.UserStats(r.Context(), u.ID, q.Get("from"), q.Get("to"))
	if err != nil {
		apiFail(w, err, "statistics")
		return
	}
	lots := []map[string]any{}
	for _, l := range st.Lots {
		lots = append(lots, map[string]any{"lot": l.Lot, "count": l.Count, "completed": l.Completed, "minutes": l.Minutes,
			"episodes": l.Episodes, "chapters": l.Chapters, "pages": l.Pages})
	}
	years := []map[string]any{}
	for _, y := range st.ByYear {
		years = append(years, map[string]any{"year": y.Year, "count": y.Count})
	}
	genres := []map[string]any{}
	for _, g := range st.TopGenres {
		genres = append(genres, map[string]any{"id": g.ID, "name": g.Name, "count": g.Count})
	}
	writeJSON(w, 200, map[string]any{"lots": lots, "total_minutes": st.TotalMinutes, "reviews": st.Reviews,
		"ratings_by_stars": st.RatingBuckets, "by_year": years, "top_genres": genres})
}

func (s *Server) apiGenres(w http.ResponseWriter, r *http.Request, u *store.User) {
	limit, offset := pageOf(r, 60, 500)
	gs, total, err := s.Store.Genres(r.Context(), limit, offset, r.URL.Query().Get("q"))
	if err != nil {
		apiFail(w, err, "genres")
		return
	}
	out := []map[string]any{}
	for _, g := range gs {
		out = append(out, map[string]any{"id": g.ID, "name": g.Name, "count": g.Count})
	}
	writeJSON(w, 200, map[string]any{"total": total, "genres": out})
}

func (s *Server) apiGenre(w http.ResponseWriter, r *http.Request, u *store.User) {
	limit, offset := pageOf(r, 50, 500)
	g, items, total, err := s.Store.GenreItems(r.Context(), r.PathValue("id"), limit, offset)
	if err != nil {
		apiErr(w, 404, "not found")
		return
	}
	writeJSON(w, 200, map[string]any{"genre": map[string]any{"id": g.ID, "name": g.Name}, "total": total, "items": toAPIItems(items)})
}

func (s *Server) apiGroup(w http.ResponseWriter, r *http.Request, u *store.User) {
	ctx := r.Context()
	g, err := s.Store.Group(ctx, r.PathValue("id"))
	if err != nil {
		apiErr(w, 404, "not found")
		return
	}
	if p, ok := s.Registry.Get(g.Source); ok && g.IsPartial {
		if gp, ok := p.(media.GroupProvider); ok {
			if d, err := gp.GroupDetails(ctx, g.Lot, g.Identifier); err == nil {
				s.Store.SaveGroupDetails(ctx, g.ID, d)
				g, _ = s.Store.Group(ctx, g.ID)
			}
		}
	}
	items, _ := s.Store.GroupItems(ctx, g.ID)
	revs, _ := s.Store.EntityReviews(ctx, u.ID, "metadata_group", g.ID)
	writeJSON(w, 200, map[string]any{"group": map[string]any{"id": g.ID, "lot": g.Lot, "source": g.Source, "identifier": g.Identifier,
		"title": g.Title, "description": g.Description, "parts": g.Parts, "images": g.Images, "source_url": g.SourceURL},
		"items": toAPIItems(items), "reviews": toAPIReviews(revs)})
}

func (s *Server) apiPerson(w http.ResponseWriter, r *http.Request, u *store.User) {
	ctx := r.Context()
	p, err := s.Store.Person(ctx, r.PathValue("id"))
	if err != nil {
		apiErr(w, 404, "not found")
		return
	}
	p = s.ensurePerson(ctx, p)
	works, _ := s.Store.PersonWorks(ctx, p.ID)
	revs, _ := s.Store.EntityReviews(ctx, u.ID, "person", p.ID)
	ws := []map[string]any{}
	for _, x := range works {
		ws = append(ws, map[string]any{"item": toAPIItem(x.Metadata), "role": x.Role, "character": x.Character})
	}
	writeJSON(w, 200, map[string]any{"person": map[string]any{"id": p.ID, "source": p.Source, "identifier": p.Identifier,
		"name": p.Name, "description": p.Description, "gender": p.Gender, "birth_date": p.BirthDate, "death_date": p.DeathDate,
		"place": p.Place, "website": p.Website, "images": p.Images, "source_url": p.SourceURL,
		"followed": s.Store.Follows(ctx, u.ID, p.ID)},
		"works": ws, "reviews": toAPIReviews(revs)})
}

// ---- moving data in and out ----

func (s *Server) apiImports(w http.ResponseWriter, r *http.Request, u *store.User) {
	reports, err := s.Imports.Reports(r.Context(), u.ID)
	if err != nil {
		apiFail(w, err, "imports")
		return
	}
	sources := []map[string]any{}
	for _, n := range s.Imports.Names() {
		c, ok := s.Imports.Lookup(n)
		if !ok {
			continue
		}
		fs := []map[string]any{}
		for _, f := range c.Fields() {
			fs = append(fs, map[string]any{"name": f.Name, "type": f.Type, "required": f.Required})
		}
		sources = append(sources, map[string]any{"source": n, "fields": fs})
	}
	rs := []map[string]any{}
	for _, x := range reports {
		rs = append(rs, map[string]any{"id": x.ID, "source": x.Source, "started_on": x.StartedOn, "finished_on": x.FinishedOn,
			"success": x.Success, "result": x.Result, "error": x.Error})
	}
	writeJSON(w, 200, map[string]any{"running": s.Imports.Running(u.ID), "sources": sources, "reports": rs})
}

// apiImportStart takes the same multipart form as the page: source, the
// source's fields and its file.
func (s *Server) apiImportStart(w http.ResponseWriter, r *http.Request, u *store.User) {
	source, opts, file, cleanup, errKey := s.importRequest(w, r)
	defer cleanup()
	switch errKey {
	case "":
	case "import.file_required":
		apiErr(w, 400, "file is required")
		return
	case "import.missing_field":
		apiErr(w, 400, "a required field is missing")
		return
	default:
		apiErr(w, 400, "unknown source")
		return
	}
	id, err := s.Imports.Start(u.ID, source, opts, file)
	if errors.Is(err, transfer.ErrBusy) {
		apiErr(w, 409, "an import is already running")
		return
	}
	if err != nil {
		apiFail(w, err, "import")
		return
	}
	writeJSON(w, 202, map[string]string{"id": id})
}

// apiNotifications lists the caller's notifications, newest first.
func (s *Server) apiNotifications(w http.ResponseWriter, r *http.Request, u *store.User) {
	limit, offset := pageOf(r, 50, 200)
	ns, err := s.Store.Notifications(r.Context(), u.ID, limit, offset)
	if err != nil {
		apiFail(w, err, "notifications")
		return
	}
	out := []map[string]any{}
	for _, n := range ns {
		out = append(out, map[string]any{"id": n.ID, "kind": n.Kind, "message": n.Message, "reply": n.Reply, "is_spoiler": n.IsSpoiler, "path": n.Path(),
			"entity_lot": n.EntityLot, "entity_id": n.EntityID, "review_id": n.ReviewID, "read": n.IsRead, "created_on": n.CreatedOn})
	}
	writeJSON(w, 200, map[string]any{"unread": s.Store.UnreadNotifications(r.Context(), u.ID), "items": out})
}

func (s *Server) apiNotificationsRead(w http.ResponseWriter, r *http.Request, u *store.User) {
	if err := s.Store.ReadNotifications(r.Context(), u.ID, ""); err != nil {
		apiFail(w, err, "notifications")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
