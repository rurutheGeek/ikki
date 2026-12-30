package web

import (
	"context"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/rurutheGeek/ikki/internal/i18n"
	"github.com/rurutheGeek/ikki/internal/media"
	"github.com/rurutheGeek/ikki/internal/store"
)

// Actions shared by the pages and the JSON API, so both check the same things
// and send the same notifications and integration pushes.

var (
	errEmpty   = errors.New("empty")
	errTooLong = errors.New("too long")
	errBadLot  = errors.New("bad entity lot")
)

func validEntityLot(lot string) bool {
	switch lot {
	case "metadata", "metadata_group", "person", "collection":
		return true
	}
	return false
}

// addSeen stores a history entry for u. With fillDates, an entry without dates
// gets today as its start (in progress) or finish (completed).
func (s *Server) addSeen(ctx context.Context, u *store.User, m *store.Metadata, x store.Seen, def media.SeenState, fillDates bool) (string, error) {
	x.UserID, x.MetadataID = u.ID, m.ID
	states := m.Lot.States()
	if !slices.Contains(states, x.State) {
		x.State = def
	}
	if !slices.Contains(states, x.State) {
		x.State = states[0]
	}
	x.Extra.Fields = media.CleanFields(m.Lot, true, x.Extra.Fields)
	if x.Progress == 0 {
		x.Progress = store.ProgressFor(m, x.Extra)
	}
	if fillDates {
		today := time.Now().Format("2006-01-02")
		if x.State == media.InProgress && x.StartedOn == "" {
			x.StartedOn = today
		}
		if x.State == media.Completed && x.FinishedOn == "" {
			x.FinishedOn = today
		}
	}
	id, err := s.Store.AddSeen(ctx, x)
	if err != nil {
		return "", err
	}
	s.pushCompleted(ctx, u.ID, m.ID, x.State, x.Extra)
	return id, nil
}

// updateSeen changes one of u's history entries. Fields left empty keep their
// old value; progress follows the episode/chapter/volume when not given.
func (s *Server) updateSeen(ctx context.Context, u *store.User, old *store.Seen, x store.Seen, progressGiven bool) error {
	m, err := s.Store.Metadata(ctx, old.MetadataID)
	if err != nil {
		return err
	}
	x.ID, x.UserID, x.MetadataID = old.ID, u.ID, old.MetadataID
	if !slices.Contains(m.Lot.States(), x.State) {
		x.State = old.State
	}
	x.Extra.Fields = media.CleanFields(m.Lot, true, x.Extra.Fields)
	if !progressGiven {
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
	if err := s.Store.UpdateSeen(ctx, x); err != nil {
		return err
	}
	if old.State != media.Completed {
		s.pushCompleted(ctx, u.ID, old.MetadataID, x.State, x.Extra)
	}
	return nil
}

// saveReview creates or updates u's review and tells the people tracking the
// work about a new public review.
func (s *Server) saveReview(ctx context.Context, u *store.User, rv store.Review) (string, error) {
	if rv.EntityLot == "" {
		rv.EntityLot = "metadata"
	}
	if !validEntityLot(rv.EntityLot) {
		return "", errBadLot
	}
	if tooLong(rv.Text, maxReviewLen) {
		return "", errTooLong
	}
	if rv.EntityID == "" || (rv.Rating == nil && strings.TrimSpace(rv.Text) == "") {
		return "", errEmpty
	}
	rv.UserID = u.ID
	var old *store.Review
	if rv.ID != "" {
		old, _ = s.Store.Review(ctx, rv.ID)
	}
	id, err := s.Store.SaveReview(ctx, rv)
	if err != nil {
		return "", err
	}
	rv.ID = id
	// what others can read for the first time: the review, or the text after the stars
	news := old == nil || old.Visibility == "private" || old.Text == "" && strings.TrimSpace(rv.Text) != ""
	if news && rv.Visibility != "private" && rv.EntityLot == "metadata" && s.Notify != nil {
		for _, uid := range s.Store.Trackers(ctx, rv.EntityID) {
			if uid != u.ID {
				s.Notify(ctx, uid, u.Name, &rv, "")
			}
		}
	}
	return id, nil
}

// addComment replies to a review u can see and tells its author and the others
// who replied.
func (s *Server) addComment(ctx context.Context, u *store.User, rv *store.Review, text string) (string, error) {
	text = strings.TrimSpace(text)
	if text == "" {
		return "", errEmpty
	}
	if tooLong(text, maxCommentLen) {
		return "", errTooLong
	}
	id, err := s.Store.AddComment(ctx, u.ID, rv.ID, text)
	if err != nil {
		return "", err
	}
	if s.Notify != nil {
		people := append(s.Store.Commenters(ctx, rv.ID), rv.UserID)
		slices.Sort(people)
		for _, uid := range slices.Compact(people) {
			if uid != u.ID && rv.CanSee(uid) {
				s.Notify(ctx, uid, u.Name, rv, id)
			}
		}
	}
	return id, nil
}

// saveMemo stores u's private note about a work.
func (s *Server) saveMemo(ctx context.Context, u *store.User, metadataID, text string) error {
	if tooLong(strings.ReplaceAll(text, "\r\n", "\n"), maxMemoLen) {
		return errTooLong
	}
	return s.Store.SaveMemo(ctx, u.ID, metadataID, text)
}

// addToCollection adds an entity to a collection u can edit, keeping only the
// information fields the collection defines.
func (s *Server) addToCollection(ctx context.Context, u *store.User, c *store.Collection, lot, id string, info map[string]string) error {
	if lot == "" {
		lot = "metadata"
	}
	if !validEntityLot(lot) || lot == "collection" {
		return errBadLot
	}
	if id == "" {
		return errEmpty
	}
	kept := map[string]string{}
	for _, f := range c.Template {
		if v := strings.TrimSpace(info[f.Name]); v != "" {
			kept[f.Name] = v
		}
	}
	if err := s.Store.AddToCollection(ctx, u.ID, c.ID, lot, id, kept); err != nil {
		return err
	}
	if lot == "metadata" {
		s.push(ctx, u.ID, "collection_add", c, id)
	}
	return nil
}

// saveCollection creates or updates a collection after checking its name.
func (s *Server) saveCollection(ctx context.Context, u *store.User, c store.Collection) (string, error) {
	c.Name = strings.TrimSpace(c.Name)
	if tooLong(c.Name, maxCollectionName) || tooLong(c.Description, maxDescriptionLen) {
		return "", errTooLong
	}
	if c.Name == "" {
		return "", errEmpty
	}
	return s.Store.SaveCollection(ctx, u.ID, c)
}

// customDetails checks a work entered by hand.
func customDetails(d media.Details) (media.Details, error) {
	d.Title = strings.TrimSpace(d.Title)
	if d.Title == "" {
		return d, errEmpty
	}
	if tooLong(d.Title, maxDescriptionLen) || tooLong(d.Description, maxReviewLen) {
		return d, errTooLong
	}
	var imgs []string
	for _, img := range d.Images {
		if img = strings.TrimSpace(img); strings.HasPrefix(img, "https://") || strings.HasPrefix(img, "http://") {
			imgs = append(imgs, img)
		}
	}
	d.Images = imgs
	var creators []media.FreeCreator
	for _, c := range d.FreeCreators {
		if c.Name = strings.TrimSpace(c.Name); c.Name != "" {
			if c.Role == "" {
				c.Role = "Creator"
			}
			creators = append(creators, c)
		}
	}
	d.FreeCreators = creators
	var genres []string
	for _, g := range d.Genres {
		if g = strings.TrimSpace(g); g != "" {
			if !d.Lot.Own() {
				g = i18n.GenreName(g)
			}
			genres = append(genres, g)
		}
	}
	d.Genres = genres
	return d, nil
}
