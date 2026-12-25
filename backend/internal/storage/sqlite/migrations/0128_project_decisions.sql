-- +goose Up
-- project_decisions is the per-project record of what was decided, why, and who
-- approved it, shared by every agent working in the project whatever its
-- provider. status moves proposed -> approved -> superseded; a superseded row
-- is never approved again, and supersedes_id points at the row it replaced.
-- files is a JSON array of the paths the decision touches.
CREATE TABLE project_decisions (
  id TEXT PRIMARY KEY,
  project_id TEXT NOT NULL,
  title TEXT NOT NULL,
  rationale TEXT NOT NULL DEFAULT '',
  status TEXT NOT NULL DEFAULT 'proposed' CHECK (status IN ('proposed', 'approved', 'superseded')),
  approved_by TEXT,
  files TEXT NOT NULL DEFAULT '[]',
  thread_id TEXT,
  supersedes_id TEXT,
  created_at_ms INTEGER NOT NULL,
  updated_at_ms INTEGER NOT NULL
);
CREATE INDEX idx_project_decisions_project ON project_decisions(project_id, created_at_ms DESC);

-- +goose Down
DROP INDEX idx_project_decisions_project;
DROP TABLE project_decisions;
