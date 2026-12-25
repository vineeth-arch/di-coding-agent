-- name: InsertDecision :exec
INSERT INTO project_decisions (
  id, project_id, title, rationale, status, approved_by, files, thread_id, supersedes_id, created_at_ms, updated_at_ms
) VALUES (
  sqlc.arg(id), sqlc.arg(project_id), sqlc.arg(title), sqlc.arg(rationale), sqlc.arg(status),
  sqlc.arg(approved_by), sqlc.arg(files), sqlc.arg(thread_id), sqlc.arg(supersedes_id),
  sqlc.arg(created_at_ms), sqlc.arg(updated_at_ms)
);

-- name: GetDecision :one
SELECT * FROM project_decisions WHERE id = sqlc.arg(id) AND project_id = sqlc.arg(project_id);

-- name: ApproveDecision :execrows
UPDATE project_decisions
SET status = 'approved', approved_by = sqlc.arg(approved_by), updated_at_ms = sqlc.arg(updated_at_ms)
WHERE id = sqlc.arg(id) AND project_id = sqlc.arg(project_id) AND status = 'proposed';

-- name: SupersedeDecision :execrows
UPDATE project_decisions
SET status = 'superseded', updated_at_ms = sqlc.arg(updated_at_ms)
WHERE id = sqlc.arg(id) AND project_id = sqlc.arg(project_id)
  AND (status = 'proposed' OR (status = 'approved' AND sqlc.arg(allow_approved) = 1));

-- name: ListDecisions :many
SELECT * FROM project_decisions
WHERE project_id = sqlc.arg(project_id)
  AND (sqlc.arg(status) = '' OR status = sqlc.arg(status))
ORDER BY created_at_ms DESC, id DESC
LIMIT sqlc.arg(row_limit);
