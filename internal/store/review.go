package store

import (
	"context"
	"encoding/json"
	"maps"
	"math"
	"slices"
	"strings"

	"github.com/rurutheGeek/ikki/internal/db"
	"github.com/rurutheGeek/ikki/internal/media"
)

type ReviewExtra struct {
	Season         int     `json:"season,omitempty"`
	Episode        int     `json:"episode,omitempty"`
	Chapter        float64 `json:"chapter,omitempty"`
	PodcastEpisode int     `json:"podcast_episode,omitempty"`
}

type Review struct {
	ID         string
	UserID     string
	UserName   string
	EntityLot  string
	EntityID   string
	Rating     *float64 // 0..100
	Text       string
	IsSpoiler  bool
	Visibility string
	Extra      ReviewExtra
	PostedOn   string
	UpdatedOn  string
	Comments   []*ReviewComment
	Progress   *ReviewProgress // on works, when the reviewer has history of it
}

// ReviewProgress is how far the reviewer got with the work. It is shown to
// everyone who can see the review; history without a review stays private.
type ReviewProgress struct {
	State     media.SeenState `json:"state"`
	Progress  float64         `json:"progress"`
	Position  SeenExtra       `json:"position"`            // of the latest entry
	Minutes   int             `json:"minutes,omitempty"`   // of all entries
	Platforms []string        `json:"platforms,omitempty"` // of all entries
	Lot       media.Lot       `json:"-"`                   // of the work
}

type ReviewComment struct {
	ID        string
	ReviewID  string
	UserID    string
	UserName  string
	Text      string
	PostedOn  string
	Likes     int
	LikedByMe bool
}

const reviewCols = `r.id, r.user_id, u.name, r.entity_lot, r.entity_id, r.rating, coalesce(r.text,''), r.is_spoiler,
	r.visibility, r.extra, r.posted_on, r.updated_on`

func scanReview(sc interface{ Scan(...any) error }) (*Review, error) {
	var r Review
	var extra string
	var rating *float64
	if err := sc.Scan(&r.ID, &r.UserID, &r.UserName, &r.EntityLot, &r.EntityID, &rating, &r.Text, &r.IsSpoiler,
		&r.Visibility, &extra, &r.PostedOn, &r.UpdatedOn); err != nil {
		return nil, err
	}
	r.Rating = rating
	json.Unmarshal([]byte(extra), &r.Extra)
	return &r, nil
}

// EntityReviews returns reviews visible to viewer: own reviews and everyone's public ones.
func (s *Store) EntityReviews(ctx context.Context, viewerID, entityLot, entityID string) ([]*Review, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT `+reviewCols+` FROM review r JOIN user u ON u.id = r.user_id
		WHERE r.entity_lot = ? AND r.entity_id = ? AND (r.user_id = ? OR r.visibility = 'public')
		ORDER BY r.posted_on DESC`, entityLot, entityID, viewerID)
	if err != nil {
		return nil, err
	}
	var out []*Review
	for rows.Next() {
		r, err := scanReview(rows)
		if err != nil {
			rows.Close()
			return nil, err
		}
		out = append(out, r)
	}
	rows.Close()
	for _, r := range out {
		r.Comments, _ = s.ReviewComments(ctx, viewerID, r.ID)
		r.Progress = s.reviewProgress(ctx, r)
	}
	return out, nil
}

func (s *Store) Review(ctx context.Context, id string) (*Review, error) {
	return scanReview(s.DB.QueryRowContext(ctx, `SELECT `+reviewCols+` FROM review r JOIN user u ON u.id = r.user_id WHERE r.id = ?`, id))
}

// reviewProgress sums up a reviewer's history of a work, or returns nil.
func (s *Store) reviewProgress(ctx context.Context, r *Review) *ReviewProgress {
	if r.EntityLot != "metadata" {
		return nil
	}
	rows, err := s.DB.QueryContext(ctx, `SELECT `+seenCols+` FROM seen WHERE user_id = ? AND metadata_id = ?
		ORDER BY last_updated_on DESC, created_on DESC`, r.UserID, r.EntityID)
	if err != nil {
		return nil
	}
	defer rows.Close()
	var p *ReviewProgress
	for rows.Next() {
		x, err := scanSeen(rows)
		if err != nil {
			return p
		}
		if p == nil {
			p = &ReviewProgress{State: x.State, Progress: x.Progress, Position: x.Extra}
			p.Position.Platform = ""
		}
		p.Minutes += x.ManualMinutes
		if x.Extra.Platform != "" && !slices.Contains(p.Platforms, x.Extra.Platform) {
			p.Platforms = append(p.Platforms, x.Extra.Platform)
		}
	}
	if p != nil {
		s.DB.QueryRowContext(ctx, `SELECT lot FROM metadata WHERE id = ?`, r.EntityID).Scan(&p.Lot)
		k := media.KindOf(p.Lot)
		maps.DeleteFunc(p.Position.Fields, func(name string, _ media.Value) bool {
			f := k.Field(name, true)
			return f == nil || !f.Shared
		})
	}
	return p
}

// CanSee reports whether viewer may see a review.
func (r *Review) CanSee(viewerID string) bool {
	return r.UserID == viewerID || r.Visibility == "public"
}

// SaveReview creates or updates a review owned by r.UserID.
func (s *Store) SaveReview(ctx context.Context, r Review) (string, error) {
	r.Extra.Chapter = finite(r.Extra.Chapter)
	extra, _ := json.Marshal(r.Extra)
	if r.Visibility != "private" {
		r.Visibility = "public"
	}
	var rating any
	if r.Rating != nil && !math.IsNaN(*r.Rating) {
		rating = clampPct(*r.Rating)
	}
	text := strings.TrimSpace(r.Text)
	if r.ID == "" {
		r.ID = db.NewID("rev")
		_, err := s.DB.ExecContext(ctx, `INSERT INTO review(id, user_id, entity_lot, entity_id, rating, text, is_spoiler, visibility, extra)
			VALUES (?,?,?,?,?,?,?,?,?)`, r.ID, r.UserID, r.EntityLot, r.EntityID, rating, nullStr(text), r.IsSpoiler, r.Visibility, string(extra))
		if err != nil {
			return "", err
		}
	} else {
		// The first text on what was only a rating is news: it goes to the top of the feed.
		now := db.Now()
		res, err := s.DB.ExecContext(ctx, `UPDATE review SET posted_on = CASE WHEN coalesce(text,'') = '' AND ? <> '' THEN ? ELSE posted_on END,
			rating=?, text=?, is_spoiler=?, visibility=?, extra=?, updated_on=? WHERE id=? AND user_id=?`,
			text, now, rating, nullStr(text), r.IsSpoiler, r.Visibility, string(extra), now, r.ID, r.UserID)
		if err != nil {
			return "", err
		}
		if n, _ := res.RowsAffected(); n == 0 {
			return "", media.ErrNotFound
		}
	}
	s.TouchUserEntity(ctx, r.UserID, r.EntityLot, r.EntityID)
	return r.ID, nil
}

func (s *Store) DeleteReview(ctx context.Context, userID, id string) error {
	res, err := s.DB.ExecContext(ctx, `DELETE FROM review WHERE id = ? AND user_id = ?`, id, userID)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return media.ErrNotFound
	}
	return nil
}

func (s *Store) ReviewComments(ctx context.Context, viewerID, reviewID string) ([]*ReviewComment, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT c.id, c.review_id, c.user_id, u.name, c.text, c.posted_on,
		(SELECT count(*) FROM review_comment_like l WHERE l.comment_id = c.id),
		EXISTS(SELECT 1 FROM review_comment_like l WHERE l.comment_id = c.id AND l.user_id = ?)
		FROM review_comment c JOIN user u ON u.id = c.user_id WHERE c.review_id = ? ORDER BY c.posted_on`, viewerID, reviewID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*ReviewComment
	for rows.Next() {
		var c ReviewComment
		if err := rows.Scan(&c.ID, &c.ReviewID, &c.UserID, &c.UserName, &c.Text, &c.PostedOn, &c.Likes, &c.LikedByMe); err != nil {
			return nil, err
		}
		out = append(out, &c)
	}
	return out, rows.Err()
}

func (s *Store) AddComment(ctx context.Context, userID, reviewID, text string) (string, error) {
	id := db.NewID("com")
	_, err := s.DB.ExecContext(ctx, `INSERT INTO review_comment(id, review_id, user_id, text) VALUES (?,?,?,?)`, id, reviewID, userID, strings.TrimSpace(text))
	return id, err
}

func (s *Store) DeleteComment(ctx context.Context, userID, id string) error {
	_, err := s.DB.ExecContext(ctx, `DELETE FROM review_comment WHERE id = ? AND user_id = ?`, id, userID)
	return err
}

func (s *Store) ToggleCommentLike(ctx context.Context, userID, id string) error {
	res, err := s.DB.ExecContext(ctx, `DELETE FROM review_comment_like WHERE comment_id = ? AND user_id = ?`, id, userID)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		// only comments on reviews the user can see
		_, err = s.DB.ExecContext(ctx, `INSERT INTO review_comment_like(comment_id, user_id)
			SELECT c.id, ? FROM review_comment c JOIN review r ON r.id = c.review_id
			WHERE c.id = ? AND (r.user_id = ? OR r.visibility = 'public')`, userID, id, userID)
	}
	return err
}

// ActivityItem is a public review shown on the dashboard feed.
type ActivityItem struct {
	Review   *Review
	Metadata *Metadata
}

// FeedFilter narrows down the feed of reviews.
type FeedFilter struct {
	ReviewFilter
	UserID        string // of the reviewer; "" for everyone
	WithText      bool   // no bare ratings
	Limit, Offset int
}

func (f FeedFilter) where(viewerID string) (string, []any) {
	q, args := ` WHERE r.entity_lot = 'metadata' AND (r.user_id = ? OR r.visibility = 'public')`, []any{viewerID}
	if f.UserID != "" {
		q += ` AND r.user_id = ?`
		args = append(args, f.UserID)
	}
	if f.WithText {
		q += ` AND coalesce(r.text,'') <> ''`
	}
	more, xs := f.ReviewFilter.where(viewerID)
	return q + more, append(args, xs...)
}

// CountRecentReviews is how many reviews RecentReviews can return in all.
func (s *Store) CountRecentReviews(ctx context.Context, viewerID string, f FeedFilter) int {
	var n int
	where, args := f.where(viewerID)
	s.DB.QueryRowContext(ctx, `SELECT count(*) FROM review r JOIN metadata m ON m.id = r.entity_id`+where, args...).Scan(&n)
	return n
}

// RecentReviews returns the newest reviews on works visible to viewer.
func (s *Store) RecentReviews(ctx context.Context, viewerID string, f FeedFilter) ([]ActivityItem, error) {
	where, args := f.where(viewerID)
	rows, err := s.DB.QueryContext(ctx, `SELECT `+reviewCols+` FROM review r JOIN user u ON u.id = r.user_id JOIN metadata m ON m.id = r.entity_id`+where+`
		ORDER BY `+f.order(ctx)+` LIMIT ? OFFSET ?`, append(args, f.Limit, f.Offset)...)
	if err != nil {
		return nil, err
	}
	var revs []*Review
	for rows.Next() {
		r, err := scanReview(rows)
		if err != nil {
			rows.Close()
			return nil, err
		}
		revs = append(revs, r)
	}
	rows.Close()
	ids := make([]string, len(revs))
	for i, r := range revs {
		ids[i] = r.EntityID
	}
	ms, err := s.MetadataMany(ctx, ids)
	if err != nil {
		return nil, err
	}
	byID := map[string]*Metadata{}
	for _, m := range ms {
		byID[m.ID] = m
	}
	out := make([]ActivityItem, 0, len(revs))
	for _, r := range revs {
		if m := byID[r.EntityID]; m != nil {
			r.Progress = s.reviewProgress(ctx, r)
			if r.Comments, err = s.ReviewComments(ctx, viewerID, r.ID); err != nil {
				return nil, err
			}
			out = append(out, ActivityItem{Review: r, Metadata: m})
		}
	}
	return out, nil
}

// AverageRating returns the mean public rating of an entity (0..100) and count.
func (s *Store) AverageRating(ctx context.Context, viewerID, entityLot, entityID string) (float64, int) {
	var avg *float64
	var n int
	s.DB.QueryRowContext(ctx, `SELECT avg(rating), count(rating) FROM review WHERE entity_lot = ? AND entity_id = ?
		AND rating IS NOT NULL AND (user_id = ? OR visibility = 'public')`, entityLot, entityID, viewerID).Scan(&avg, &n)
	if avg == nil {
		return 0, 0
	}
	return *avg, n
}

// RatingDiff is a work rated by two users.
type RatingDiff struct {
	Metadata *Metadata
	A, B     float64
	Diff     float64
}

// RatingDifferences returns works both users rated publicly, biggest disagreement first.
func (s *Store) RatingDifferences(ctx context.Context, userA, userB string, limit int) ([]RatingDiff, error) {
	// latest rated review per user and work
	rows, err := s.DB.QueryContext(ctx, `WITH
		ra AS (SELECT entity_id, rating, row_number() OVER (PARTITION BY entity_id ORDER BY posted_on DESC) n FROM review
			WHERE entity_lot = 'metadata' AND user_id = ? AND rating IS NOT NULL),
		rb AS (SELECT entity_id, rating, row_number() OVER (PARTITION BY entity_id ORDER BY posted_on DESC) n FROM review
			WHERE entity_lot = 'metadata' AND user_id = ? AND rating IS NOT NULL AND visibility = 'public')
		SELECT ra.entity_id, ra.rating, rb.rating, abs(ra.rating - rb.rating) d FROM ra JOIN rb ON ra.entity_id = rb.entity_id
		WHERE ra.n = 1 AND rb.n = 1 ORDER BY d DESC LIMIT ?`, userA, userB, limit)
	if err != nil {
		return nil, err
	}
	var out []RatingDiff
	var ids []string
	for rows.Next() {
		var id string
		var d RatingDiff
		rows.Scan(&id, &d.A, &d.B, &d.Diff)
		ids = append(ids, id)
		out = append(out, d)
	}
	rows.Close()
	ms, err := s.MetadataMany(ctx, ids)
	if err != nil {
		return nil, err
	}
	byID := map[string]*Metadata{}
	for _, m := range ms {
		byID[m.ID] = m
	}
	res := out[:0]
	for i := range out {
		if m := byID[ids[i]]; m != nil {
			out[i].Metadata = m
			res = append(res, out[i])
		}
	}
	return res, nil
}
