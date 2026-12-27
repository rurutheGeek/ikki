-- The notifications inside ikki. The rows from before this only say what was
-- sent elsewhere (lot 'info') and are not shown.
ALTER TABLE notification ADD COLUMN entity_lot TEXT NOT NULL DEFAULT '';
ALTER TABLE notification ADD COLUMN entity_id TEXT NOT NULL DEFAULT '';
ALTER TABLE notification ADD COLUMN review_id TEXT REFERENCES review(id) ON DELETE CASCADE;
ALTER TABLE notification ADD COLUMN comment_id TEXT REFERENCES review_comment(id) ON DELETE CASCADE;
ALTER TABLE notification ADD COLUMN is_read INTEGER NOT NULL DEFAULT 0;
CREATE INDEX notification_user ON notification(user_id, created_on);
CREATE INDEX notification_review ON notification(review_id);
CREATE INDEX notification_comment ON notification(comment_id);
