package memoryservice

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/gluonfield/jaz/backend/internal/mcpsession"
	"github.com/gluonfield/jaz/backend/internal/projects"
	"github.com/gluonfield/jaz/backend/internal/qa"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

const (
	RunQAToolName = "run_qa"

	qaDefaultTimeout = 600
	qaMaxTimeout     = 1800
	qaMaxMarkdown    = 24 << 10
)

// QAFolders resolves a project id to the folder its chats run in.
type QAFolders interface {
	StartFolder(ctx context.Context, id string) (*projects.StartFolder, error)
}

type RunQAInput struct {
	Suites         []string `json:"suites,omitempty" jsonschema:"subset of go, vitest, playwright; omit to run every detected suite"`
	TimeoutSeconds int      `json:"timeout_seconds,omitempty" jsonschema:"per-suite timeout, 1 to 1800, default 600"`
}

type RunQAOutput struct {
	Passed   bool             `json:"passed"`
	Totals   []qa.SuiteTotals `json:"totals"`
	Markdown string           `json:"markdown"`
}

type qaTools struct{ service *Service }

func (s *Service) addQATools(server *mcp.Server) {
	if s.qaFolders == nil || s.decisionProjects == nil {
		return
	}
	mcp.AddTool(server, &mcp.Tool{
		Name:  RunQAToolName,
		Title: "Run project QA",
		Description: "Run this project's test suites (go, vitest, playwright) and return the evidence bundle. " +
			"Call it after making a fix to verify it. If it still fails after 3 failed attempts, stop and report what you found instead of trying again.",
	}, qaTools{service: s}.Run)
}

func (t qaTools) Run(ctx context.Context, req *mcp.CallToolRequest, in RunQAInput) (*mcp.CallToolResult, RunQAOutput, error) {
	s := t.service
	if s.qaFolders == nil || s.decisionProjects == nil {
		return nil, RunQAOutput{}, errors.New("QA is not available")
	}
	var projectID string
	if sessionID := mcpsession.SessionID(req); sessionID != "" {
		var err error
		if projectID, err = s.decisionProjects.ProjectForSession(ctx, sessionID); err != nil {
			return nil, RunQAOutput{}, err
		}
	}
	if projectID == "" {
		return nil, RunQAOutput{}, errors.New("this chat is not in a project")
	}
	folder, err := s.qaFolders.StartFolder(ctx, projectID)
	if err != nil {
		return nil, RunQAOutput{}, fmt.Errorf("project folder: %w", err)
	}
	if folder == nil || folder.Path == "" {
		return nil, RunQAOutput{}, errors.New("project has no folder")
	}
	dir := folder.Path

	release, ok := qa.TryLock(projectID)
	if !ok {
		return nil, RunQAOutput{}, errors.New("a QA run is already in progress for this project; wait for it to finish and call run_qa again")
	}
	defer release()

	suites, err := qa.Detect(dir)
	if err != nil {
		return nil, RunQAOutput{}, err
	}
	if len(in.Suites) > 0 {
		want := map[string]bool{}
		for _, k := range in.Suites {
			want[strings.TrimSpace(k)] = true
		}
		kept := suites[:0]
		for _, su := range suites {
			if want[su.Kind] {
				kept = append(kept, su)
			}
		}
		suites = kept
	}
	timeout := in.TimeoutSeconds
	if timeout <= 0 {
		timeout = qaDefaultTimeout
	}
	timeout = min(max(timeout, 1), qaMaxTimeout)
	res, err := qa.Run(ctx, dir, suites, qa.Options{Timeout: time.Duration(timeout) * time.Second})
	if err != nil {
		return nil, RunQAOutput{}, err
	}
	bundle, err := qa.Evidence(ctx, dir, res)
	if err != nil {
		return nil, RunQAOutput{}, err
	}
	passed := len(res.Suites) > 0
	for _, sr := range res.Suites {
		if sr.Status != "passed" {
			passed = false
		}
	}
	md := bundle.Markdown()
	if len(md) > qaMaxMarkdown {
		cut := qaMaxMarkdown
		for cut > 0 && md[cut]&0xC0 == 0x80 { // do not split a UTF-8 rune
			cut--
		}
		md = md[:cut] + "\n\n[truncated]\n"
	}
	return nil, RunQAOutput{Passed: passed, Totals: bundle.Totals, Markdown: md}, nil
}
