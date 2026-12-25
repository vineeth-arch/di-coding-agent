package memoryservice

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/gluonfield/jaz/backend/internal/mcpsession"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

const (
	RecordDecisionToolName = "record_decision"
	ListDecisionsToolName  = "list_decisions"
)

type decisionTools struct {
	service *Service
}

type RecordDecisionInput struct {
	Title        string   `json:"title" jsonschema:"short statement of what was decided"`
	Rationale    string   `json:"rationale,omitempty" jsonschema:"why it was decided, including alternatives rejected"`
	Files        []string `json:"files,omitempty" jsonschema:"project paths the decision affects"`
	SupersedesID string   `json:"supersedes_id,omitempty" jsonschema:"id of an earlier decision this replaces; it becomes superseded"`
}

type RecordDecisionOutput struct {
	Decision Decision `json:"decision"`
}

type ListDecisionsInput struct {
	Status string `json:"status,omitempty" jsonschema:"proposed, approved or superseded; omit for all"`
	Limit  int    `json:"limit,omitempty" jsonschema:"default 20, max 100"`
}

type ListDecisionsOutput struct {
	Decisions []Decision `json:"decisions"`
}

func (s *Service) addDecisionTools(server *mcp.Server) {
	if s.decisions == nil || s.decisionProjects == nil {
		return
	}
	tools := decisionTools{service: s}
	mcp.AddTool(server, &mcp.Tool{
		Name:        RecordDecisionToolName,
		Title:       "Record project decision",
		Description: "Record a decision made in this project so other agents and later sessions know what was decided and why. It is saved as proposed; the user approves it. Set supersedes_id to replace an earlier decision.",
	}, tools.Record)
	mcp.AddTool(server, &mcp.Tool{
		Name:        ListDecisionsToolName,
		Title:       "List project decisions",
		Description: "List this project's recorded decisions, newest first, with their rationale, status and who approved them. Check it before changing direction.",
	}, tools.List)
}

// project resolves the calling chat's project, the way the project file tools
// do, and fails rather than guessing when the chat has none.
func (t decisionTools) project(ctx context.Context, req *mcp.CallToolRequest) (projectID, sessionID string, err error) {
	if t.service.decisions == nil || t.service.decisionProjects == nil {
		return "", "", errors.New("project decisions are not available")
	}
	sessionID = mcpsession.SessionID(req)
	if sessionID != "" {
		projectID, err = t.service.decisionProjects.ProjectForSession(ctx, sessionID)
		if err != nil {
			return "", "", err
		}
	}
	if projectID == "" {
		return "", "", errors.New("this chat is not in a project")
	}
	return projectID, sessionID, nil
}

func (t decisionTools) Record(ctx context.Context, req *mcp.CallToolRequest, in RecordDecisionInput) (*mcp.CallToolResult, RecordDecisionOutput, error) {
	projectID, sessionID, err := t.project(ctx, req)
	if err != nil {
		return nil, RecordDecisionOutput{}, err
	}
	next := Decision{ProjectID: projectID, Title: in.Title, Rationale: in.Rationale, Files: in.Files, ThreadID: sessionID}
	var d Decision
	if id := strings.TrimSpace(in.SupersedesID); id != "" {
		d, err = t.service.decisions.Supersede(ctx, projectID, id, next, SupersedeOpts{})
	} else {
		d, err = t.service.decisions.Record(ctx, next)
	}
	if err != nil {
		return nil, RecordDecisionOutput{}, err
	}
	return nil, RecordDecisionOutput{Decision: d}, nil
}

func (t decisionTools) List(ctx context.Context, req *mcp.CallToolRequest, in ListDecisionsInput) (*mcp.CallToolResult, ListDecisionsOutput, error) {
	projectID, _, err := t.project(ctx, req)
	if err != nil {
		return nil, ListDecisionsOutput{}, err
	}
	ds, err := t.service.decisions.List(ctx, projectID, strings.TrimSpace(in.Status), in.Limit)
	if err != nil {
		return nil, ListDecisionsOutput{}, fmt.Errorf("list decisions: %w", err)
	}
	return nil, ListDecisionsOutput{Decisions: ds}, nil
}
