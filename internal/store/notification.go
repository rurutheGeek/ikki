package store

import (
	"context"

	"github.com/rurutheGeek/ikki/internal/db"
)

// Kinds of notifications. NewReview and ReviewReply are about a review.
const (
	NotifyNewReview     = "new_review"
	NotifyReviewReply   = "review_reply"
	NotifyNewEpisode    = "new_episode"
	NotifyStatusChanged = "status_changed"
	NotifyReleased      = "released"
	NotifyReminder      = "reminder"
	NotifyNewWork       = "new_work"
)

// Notification tells a user about something. It is shown in ikki and sent to
// the platforms the user has set up.
type Notification struct {
	ID        string
	Kind      string
	Message   string
	EntityLot string
	EntityID  string
	ReviewID  string
	CommentID string
	IsRead    bool
	CreatedOn string
	Metadata  *Metadata // the work, when it is about one
	Reply     string    // the text of the reply
	IsSpoiler bool      // the review replied to has spoilers
}

// Path is the page a notification leads to, "" for none.
func (n Notification) Path() string {
	dir := map[string]string{"metadata": "/item/", "metadata_group": "/group/", "person": "/person/", "collection": "/collections/"}[n.EntityLot]
	if dir == "" || n.EntityID == "" {
		return ""
	}
	if n.ReviewID != "" {
		return dir + n.EntityID + "#review-" + n.ReviewID
	}
	return dir + n.EntityID
}

// keptNotifications is how many of the newest a user keeps.
const keptNotifications = 200

// shownNotifications picks what a user can open: a review that was made
// private takes its notifications along.
const shownNotifications = ` FROM notification n LEFT JOIN review r ON r.id = n.review_id
	WHERE n.user_id = ? AND n.lot <> 'info' AND (n.review_id IS NULL OR r.user_id = n.user_id OR r.visibility = 'public')`

// AddNotification stores a notification. A review has one at a time: its text
// often follows the stars.
func (s *Store) AddNotification(ctx context.Context, userID string, n Notification, sent bool) error {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if n.Kind == NotifyNewReview {
		if _, err := tx.ExecContext(ctx, `DELETE FROM notification WHERE review_id = ? AND user_id = ? AND lot = ?`, n.ReviewID, userID, n.Kind); err != nil {
			return err
		}
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO notification(id, user_id, lot, message, is_sent, entity_lot, entity_id, review_id, comment_id, created_on)
		VALUES (?,?,?,?,?,?,?,?,?,?)`, db.NewID("msg"), userID, n.Kind, n.Message, sent, n.EntityLot, n.EntityID, nullStr(n.ReviewID), nullStr(n.CommentID), db.Now()); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM notification WHERE user_id = ? AND id NOT IN
		(SELECT id FROM notification WHERE user_id = ? ORDER BY created_on DESC, rowid DESC LIMIT ?)`, userID, userID, keptNotifications); err != nil {
		return err
	}
	return tx.Commit()
}

// Notifications returns the newest notifications of a user.
func (s *Store) Notifications(ctx context.Context, userID string, limit, offset int) ([]Notification, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT n.id, n.lot, n.message, n.entity_lot, n.entity_id, coalesce(n.review_id,''), coalesce(n.comment_id,''),
		n.is_read, n.created_on, coalesce(r.is_spoiler, 0), coalesce((SELECT c.text FROM review_comment c WHERE c.id = n.comment_id), '')`+shownNotifications+`
		ORDER BY n.created_on DESC, n.rowid DESC LIMIT ? OFFSET ?`, userID, limit, offset)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Notification
	var works []string
	for rows.Next() {
		var n Notification
		if err := rows.Scan(&n.ID, &n.Kind, &n.Message, &n.EntityLot, &n.EntityID, &n.ReviewID, &n.CommentID,
			&n.IsRead, &n.CreatedOn, &n.IsSpoiler, &n.Reply); err != nil {
			return nil, err
		}
		if n.EntityLot == "metadata" {
			works = append(works, n.EntityID)
		}
		out = append(out, n)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	rows.Close()
	ms, err := s.MetadataMany(ctx, works)
	if err != nil {
		return nil, err
	}
	byID := map[string]*Metadata{}
	for _, m := range ms {
		byID[m.ID] = m
	}
	for i := range out {
		if out[i].EntityLot == "metadata" {
			out[i].Metadata = byID[out[i].EntityID]
		}
	}
	return out, nil
}

// UnreadNotifications counts what a user has not seen.
func (s *Store) UnreadNotifications(ctx context.Context, userID string) int {
	var n int
	s.DB.QueryRowContext(ctx, `SELECT count(*)`+shownNotifications+` AND n.is_read = 0`, userID).Scan(&n)
	return n
}

// ReadNotifications marks the notifications of a user as read: all of them,
// or those about one work. It writes only when there are any.
func (s *Store) ReadNotifications(ctx context.Context, userID, metadataID string) error {
	where, args := ` FROM notification WHERE user_id = ? AND is_read = 0`, []any{userID}
	if metadataID != "" {
		where += ` AND entity_lot = 'metadata' AND entity_id = ?`
		args = append(args, metadataID)
	}
	var some bool
	if err := s.DB.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1`+where+`)`, args...).Scan(&some); err != nil || !some {
		return err
	}
	_, err := s.DB.ExecContext(ctx, `UPDATE notification SET is_read = 1 WHERE id IN (SELECT id`+where+`)`, args...)
	return err
}

// Commenters are the people who replied to a review.
func (s *Store) Commenters(ctx context.Context, reviewID string) []string {
	rows, err := s.DB.QueryContext(ctx, `SELECT DISTINCT user_id FROM review_comment WHERE review_id = ?`, reviewID)
	if err != nil {
		return nil
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var u string
		rows.Scan(&u)
		out = append(out, u)
	}
	return out
}
