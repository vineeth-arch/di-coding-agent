-- +goose Up
-- snoozed_until_ms hides an idle, read thread from the list until then; 0 is
-- not snoozed. Written only by the person; session upserts leave it alone.
ALTER TABLE threads ADD COLUMN snoozed_until_ms INTEGER NOT NULL DEFAULT 0;

-- +goose Down
ALTER TABLE threads DROP COLUMN snoozed_until_ms;
