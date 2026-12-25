package memoryservice

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/gluonfield/jaz/backend/internal/storage/sqlite/generated/projectdecisions"
)

const (
	DecisionProposed   = "proposed"
	DecisionApproved   = "approved"
	DecisionSuperseded = "superseded"

	defaultDecisionLimit = 20
	maxDecisionLimit     = 100
)

var (
	ErrInvalidDecision    = errors.New("invalid decision")
	ErrDecisionNotFound   = errors.New("decision not found")
	ErrDecisionSuperseded = errors.New("decision is superseded")
)

// Decision is one entry in a project's shared record of what was decided and
// why, readable by every agent working in the project.
type Decision struct {
	ID           string    `json:"id"`
	ProjectID    string    `json:"project_id"`
	Title        string    `json:"title"`
	Rationale    string    `json:"rationale"`
	Status       string    `json:"status"`
	ApprovedBy   string    `json:"approved_by,omitempty"`
	Files        []string  `json:"files"`
	ThreadID     string    `json:"thread_id,omitempty"`
	SupersedesID string    `json:"supersedes_id,omitempty"`
	CreatedAt    time.Time `json:"created_at"`
	UpdatedAt    time.Time `json:"updated_at"`
}

// DecisionStore persists project decisions in the jaz sqlite database.
type DecisionStore struct {
	db  *sql.DB
	now func() time.Time
}

func NewDecisionStore(db *sql.DB) *DecisionStore {
	return &DecisionStore{db: db, now: func() time.Time { return time.Now().UTC() }}
}

// Record adds a proposed decision. Approval is a separate step.
func (s *DecisionStore) Record(ctx context.Context, d Decision) (Decision, error) {
	return s.insert(ctx, projectdecisions.New(s.db), d)
}

func (s *DecisionStore) insert(ctx context.Context, q *projectdecisions.Queries, d Decision) (Decision, error) {
	d.Title = strings.TrimSpace(d.Title)
	d.ProjectID = strings.TrimSpace(d.ProjectID)
	if d.ProjectID == "" {
		return Decision{}, fmt.Errorf("%w: project is required", ErrInvalidDecision)
	}
	if d.Title == "" {
		return Decision{}, fmt.Errorf("%w: title is required", ErrInvalidDecision)
	}
	if d.Files == nil {
		d.Files = []string{}
	}
	files, err := json.Marshal(d.Files)
	if err != nil {
		return Decision{}, err
	}
	id, err := newDecisionID()
	if err != nil {
		return Decision{}, err
	}
	now := s.now().UTC().Truncate(time.Millisecond)
	d.ID, d.Status, d.ApprovedBy, d.CreatedAt, d.UpdatedAt = id, DecisionProposed, "", now, now
	err = q.InsertDecision(ctx, projectdecisions.InsertDecisionParams{
		ID: d.ID, ProjectID: d.ProjectID, Title: d.Title, Rationale: d.Rationale, Status: d.Status,
		Files: string(files), ThreadID: nullString(d.ThreadID), SupersedesID: nullString(d.SupersedesID),
		CreatedAtMs: now.UnixMilli(), UpdatedAtMs: now.UnixMilli(),
	})
	return d, err
}

// Approve marks a proposed decision approved by approvedBy (a user or agent
// name). Approving an approved decision is a no-op that keeps the original
// approver; a superseded decision can never be approved.
func (s *DecisionStore) Approve(ctx context.Context, projectID, id, approvedBy string) (Decision, error) {
	approvedBy = strings.TrimSpace(approvedBy)
	if approvedBy == "" {
		return Decision{}, fmt.Errorf("%w: approved_by is required", ErrInvalidDecision)
	}
	q := projectdecisions.New(s.db)
	n, err := q.ApproveDecision(ctx, projectdecisions.ApproveDecisionParams{
		ApprovedBy: nullString(approvedBy), UpdatedAtMs: s.now().UnixMilli(), ID: id, ProjectID: projectID,
	})
	if err != nil {
		return Decision{}, err
	}
	d, err := s.get(ctx, q, projectID, id)
	if err != nil {
		return Decision{}, err
	}
	if n == 0 && d.Status == DecisionSuperseded {
		return Decision{}, fmt.Errorf("%w: %s", ErrDecisionSuperseded, id)
	}
	return d, nil
}

// Supersede marks decision oldID superseded and records next, which points back
// at it, as a new proposed decision in the same project. Both writes happen in
// one transaction.
func (s *DecisionStore) Supersede(ctx context.Context, projectID, oldID string, next Decision) (Decision, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return Decision{}, err
	}
	defer tx.Rollback()
	q := projectdecisions.New(tx)
	old, err := s.get(ctx, q, projectID, oldID)
	if err != nil {
		return Decision{}, err
	}
	if old.Status == DecisionSuperseded {
		return Decision{}, fmt.Errorf("%w: %s", ErrDecisionSuperseded, oldID)
	}
	next.ProjectID, next.SupersedesID = projectID, oldID
	created, err := s.insert(ctx, q, next)
	if err != nil {
		return Decision{}, err
	}
	if _, err := q.SupersedeDecision(ctx, projectdecisions.SupersedeDecisionParams{
		UpdatedAtMs: created.UpdatedAt.UnixMilli(), ID: oldID, ProjectID: projectID,
	}); err != nil {
		return Decision{}, err
	}
	return created, tx.Commit()
}

// List returns a project's decisions, newest first. status filters to one
// status when set; limit defaults to 20 and is capped at 100.
func (s *DecisionStore) List(ctx context.Context, projectID, status string, limit int) ([]Decision, error) {
	if !validDecisionStatus(status, true) {
		return nil, fmt.Errorf("%w: status must be proposed, approved or superseded", ErrInvalidDecision)
	}
	if limit <= 0 {
		limit = defaultDecisionLimit
	}
	rows, err := projectdecisions.New(s.db).ListDecisions(ctx, projectdecisions.ListDecisionsParams{
		ProjectID: projectID, Status: status, RowLimit: int64(min(limit, maxDecisionLimit)),
	})
	if err != nil {
		return nil, err
	}
	out := make([]Decision, 0, len(rows))
	for _, row := range rows {
		out = append(out, decisionFromRow(row))
	}
	return out, nil
}

func (s *DecisionStore) get(ctx context.Context, q *projectdecisions.Queries, projectID, id string) (Decision, error) {
	row, err := q.GetDecision(ctx, projectdecisions.GetDecisionParams{ID: id, ProjectID: projectID})
	if errors.Is(err, sql.ErrNoRows) {
		return Decision{}, fmt.Errorf("%w: %s", ErrDecisionNotFound, id)
	}
	if err != nil {
		return Decision{}, err
	}
	return decisionFromRow(row), nil
}

func decisionFromRow(row projectdecisions.ProjectDecision) Decision {
	files := []string{}
	_ = json.Unmarshal([]byte(row.Files), &files)
	return Decision{
		ID: row.ID, ProjectID: row.ProjectID, Title: row.Title, Rationale: row.Rationale, Status: row.Status,
		ApprovedBy: row.ApprovedBy.String, Files: files, ThreadID: row.ThreadID.String, SupersedesID: row.SupersedesID.String,
		CreatedAt: time.UnixMilli(row.CreatedAtMs).UTC(), UpdatedAt: time.UnixMilli(row.UpdatedAtMs).UTC(),
	}
}

func validDecisionStatus(status string, allowEmpty bool) bool {
	switch status {
	case DecisionProposed, DecisionApproved, DecisionSuperseded:
		return true
	}
	return allowEmpty && status == ""
}

func nullString(s string) sql.NullString {
	return sql.NullString{String: s, Valid: s != ""}
}

func newDecisionID() (string, error) {
	var b [8]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	return "dec_" + hex.EncodeToString(b[:]), nil
}

// DecisionProjects resolves the project a chat session works in. It returns
// "" when the session is not in a project.
type DecisionProjects interface {
	ProjectForSession(ctx context.Context, sessionID string) (string, error)
}
