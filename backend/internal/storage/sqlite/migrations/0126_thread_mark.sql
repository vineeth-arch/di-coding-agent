-- +goose Up
-- user_mark is the person's own status for a thread (done, in_progress,
-- review, on_hold, blocked). Only SetUserMark writes it; session upserts
-- leave it alone so a stale in-memory session never clears a mark.
ALTER TABLE threads ADD COLUMN user_mark TEXT NOT NULL DEFAULT '';

-- +goose Down
ALTER TABLE threads DROP COLUMN user_mark;
