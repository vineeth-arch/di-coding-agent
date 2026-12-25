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
	"unicode/utf8"

	"github.com/gluonfield/jaz/backend/internal/storage/sqlite/generated/projectdecisions"
)

const (
	DecisionProposed   = "proposed"
	DecisionApproved   = "approved"
	DecisionSuperseded = "superseded"

	defaultDecisionLimit = 20
	maxDecisionLimit     = 100

	maxTitleLen     = 200
	maxRationaleLen = 8000
	maxFiles        = 50
	maxFileLen      = 500
)

var (
	ErrInvalidDecision    = errors.New("invalid decision")
	ErrDecisionNotFound   = errors.New("decision not found")
	ErrDecisionSuperseded = errors.New("decision is superseded")
	ErrDecisionApproved   = errors.New("approved decisions can only be superseded by the user")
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
	d.SupersedesID = ""
	return s.insert(ctx, projectdecisions.New(s.db), d)
}

// normalizeDecision trims and validates the caller-supplied fields.
func normalizeDecision(d Decision) (Decision, error) {
	d.ProjectID = strings.TrimSpace(d.ProjectID)
	d.Title = strings.TrimSpace(d.Title)
	d.Rationale = strings.TrimSpace(d.Rationale)
	d.ThreadID = strings.TrimSpace(d.ThreadID)
	d.SupersedesID = strings.TrimSpace(d.SupersedesID)
	switch {
	case d.ProjectID == "":
		return Decision{}, fmt.Errorf("%w: project is required", ErrInvalidDecision)
	case d.Title == "":
		return Decision{}, fmt.Errorf("%w: title is required", ErrInvalidDecision)
	case utf8.RuneCountInString(d.Title) > maxTitleLen:
		return Decision{}, fmt.Errorf("%w: title is longer than %d characters", ErrInvalidDecision, maxTitleLen)
	case utf8.RuneCountInString(d.Rationale) > maxRationaleLen:
		return Decision{}, fmt.Errorf("%w: rationale is longer than %d characters", ErrInvalidDecision, maxRationaleLen)
	}
	files := make([]string, 0, len(d.Files))
	for _, f := range d.Files {
		f = strings.TrimSpace(f)
		if f == "" {
			continue
		}
		if utf8.RuneCountInString(f) > maxFileLen {
			return Decision{}, fmt.Errorf("%w: file path is longer than %d characters", ErrInvalidDecision, maxFileLen)
		}
		if strings.HasPrefix(f, "/") || strings.HasPrefix(f, `\`) || (len(f) >= 2 && f[1] == ':') {
			return Decision{}, fmt.Errorf("%w: file %q must be project-relative, not absolute", ErrInvalidDecision, f)
		}
		for _, seg := range strings.FieldsFunc(f, func(r rune) bool { return r == '/' || r == '\\' }) {
			if seg == ".." {
				return Decision{}, fmt.Errorf("%w: file %q must not contain '..'", ErrInvalidDecision, f)
			}
		}
		files = append(files, f)
	}
	if len(files) > maxFiles {
		return Decision{}, fmt.Errorf("%w: more than %d files", ErrInvalidDecision, maxFiles)
	}
	d.Files = files
	return d, nil
}

// SupersedeOpts controls Supersede. Agents must leave AllowApproved false so
// they cannot demote a decision the user approved.
type SupersedeOpts struct {
	AllowApproved bool
}

func (s *DecisionStore) insert(ctx context.Context, q *projectdecisions.Queries, d Decision) (Decision, error) {
	d, err := normalizeDecision(d)
	if err != nil {
		return Decision{}, err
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
	projectID, id, approvedBy = strings.TrimSpace(projectID), strings.TrimSpace(id), strings.TrimSpace(approvedBy)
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
// one transaction, and the update runs first so a concurrent loser gets a typed
// error. Approved decisions are only superseded when opts.AllowApproved is set.
func (s *DecisionStore) Supersede(ctx context.Context, projectID, oldID string, next Decision, opts SupersedeOpts) (Decision, error) {
	projectID, oldID = strings.TrimSpace(projectID), strings.TrimSpace(oldID)
	next.ProjectID, next.SupersedesID = projectID, oldID
	next, err := normalizeDecision(next)
	if err != nil {
		return Decision{}, err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return Decision{}, err
	}
	defer tx.Rollback()
	q := projectdecisions.New(tx)
	allow := int64(0)
	if opts.AllowApproved {
		allow = 1
	}
	n, err := q.SupersedeDecision(ctx, projectdecisions.SupersedeDecisionParams{
		UpdatedAtMs: s.now().UnixMilli(), AllowApproved: allow, ID: oldID, ProjectID: projectID,
	})
	if err != nil {
		return Decision{}, err
	}
	if n != 1 {
		old, err := s.get(ctx, q, projectID, oldID)
		if err != nil {
			return Decision{}, err
		}
		if old.Status == DecisionSuperseded {
			return Decision{}, fmt.Errorf("%w: %s", ErrDecisionSuperseded, oldID)
		}
		return Decision{}, fmt.Errorf("%w: %s", ErrDecisionApproved, oldID)
	}
	created, err := s.insert(ctx, q, next)
	if err != nil {
		return Decision{}, err
	}
	return created, tx.Commit()
}

// List returns a project's decisions, newest first. status filters to one
// status when set; limit defaults to 20 and is capped at 100.
func (s *DecisionStore) List(ctx context.Context, projectID, status string, limit int) ([]Decision, error) {
	projectID, status = strings.TrimSpace(projectID), strings.TrimSpace(status)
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
		d, err := decisionFromRow(row)
		if err != nil {
			return nil, err
		}
		out = append(out, d)
	}
	return out, nil
}

func (s *DecisionStore) get(ctx context.Context, q *projectdecisions.Queries, projectID, id string) (Decision, error) {
	projectID, id = strings.TrimSpace(projectID), strings.TrimSpace(id)
	row, err := q.GetDecision(ctx, projectdecisions.GetDecisionParams{ID: id, ProjectID: projectID})
	if errors.Is(err, sql.ErrNoRows) {
		return Decision{}, fmt.Errorf("%w: %s", ErrDecisionNotFound, id)
	}
	if err != nil {
		return Decision{}, err
	}
	return decisionFromRow(row)
}

func decisionFromRow(row projectdecisions.ProjectDecision) (Decision, error) {
	files := []string{}
	if err := json.Unmarshal([]byte(row.Files), &files); err != nil {
		return Decision{}, fmt.Errorf("decision %s has invalid files: %w", row.ID, err)
	}
	return Decision{
		ID: row.ID, ProjectID: row.ProjectID, Title: row.Title, Rationale: row.Rationale, Status: row.Status,
		ApprovedBy: row.ApprovedBy.String, Files: files, ThreadID: row.ThreadID.String, SupersedesID: row.SupersedesID.String,
		CreatedAt: time.UnixMilli(row.CreatedAtMs).UTC(), UpdatedAt: time.UnixMilli(row.UpdatedAtMs).UTC(),
	}, nil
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
