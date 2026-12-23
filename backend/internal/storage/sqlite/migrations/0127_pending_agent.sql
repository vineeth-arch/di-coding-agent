-- +goose Up
-- pending_agent is the model selection a thread switches to before its next
-- turn starts: the JSON of an AgentSelection, NULL when none. It lives on the
-- thread, not its turn, so it outlives the turn that was running when it was
-- picked. Only the pending-selection queries write it; session upserts leave
-- it alone so a stale in-memory session never clears it.
ALTER TABLE threads ADD COLUMN pending_agent TEXT;
UPDATE threads SET pending_agent = json_extract(turn, '$.next_agent')
WHERE turn <> '' AND json_valid(turn) AND json_type(turn, '$.next_agent') = 'object';
UPDATE threads SET turn = json_remove(turn, '$.next_agent')
WHERE turn <> '' AND json_valid(turn) AND json_type(turn, '$.next_agent') IS NOT NULL;

-- +goose Down
ALTER TABLE threads DROP COLUMN pending_agent;
