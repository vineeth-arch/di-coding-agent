-- +goose Up
-- supervised: 1 asks the person before each command or edit the thread's agent
-- makes. Written only when the thread is created; session upserts leave it alone.
ALTER TABLE threads ADD COLUMN supervised INTEGER NOT NULL DEFAULT 0;

-- +goose Down
ALTER TABLE threads DROP COLUMN supervised;
