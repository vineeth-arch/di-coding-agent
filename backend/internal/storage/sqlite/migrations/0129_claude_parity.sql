-- +goose Up
-- pure_mode: 1 runs the thread as stock Claude Code (no Jaz system prompt
-- append, no jaztools MCP). Written only by the pure-mode queries.
ALTER TABLE threads ADD COLUMN pure_mode INTEGER NOT NULL DEFAULT 0;
-- checkpoints: one shadow-git snapshot of the thread's working tree taken
-- when a user turn starts; rewind restores files to commit_sha.
CREATE TABLE thread_checkpoints (
    id TEXT PRIMARY KEY,
    thread_id TEXT NOT NULL REFERENCES threads(id) ON DELETE CASCADE,
    message_id TEXT NOT NULL,
    commit_sha TEXT NOT NULL,
    created_at TEXT NOT NULL
);
CREATE INDEX thread_checkpoints_thread ON thread_checkpoints(thread_id, created_at);

-- +goose Down
DROP TABLE thread_checkpoints;
ALTER TABLE threads DROP COLUMN pure_mode;
