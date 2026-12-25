package github

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"time"
)

type WorkflowRun struct {
	ID           int64     `json:"databaseId"`
	Name         string    `json:"name"`
	WorkflowName string    `json:"workflowName"`
	DisplayTitle string    `json:"displayTitle"`
	Status       string    `json:"status"`
	Conclusion   string    `json:"conclusion"`
	HeadBranch   string    `json:"headBranch"`
	HeadSHA      string    `json:"headSha"`
	Event        string    `json:"event"`
	URL          string    `json:"url"`
	CreatedAt    time.Time `json:"createdAt"`
}

const runFields = "databaseId,name,workflowName,displayTitle,status,conclusion,headBranch,headSha,event,url,createdAt"

// BranchRuns lists Actions runs for a branch.
func (s *Service) BranchRuns(ctx context.Context, repo, branch string, limit int) ([]WorkflowRun, error) {
	if err := checkRepo(repo); err != nil {
		return nil, err
	}
	if err := checkBranch(branch); err != nil {
		return nil, err
	}
	limit, err := normalizeLimit(limit)
	if err != nil {
		return nil, err
	}
	out, err := gh(ctx, "run", "list", "--repo", repo, "--branch="+branch, "--limit", strconv.Itoa(limit), "--json", runFields)
	if err != nil {
		return nil, err
	}
	runs := []WorkflowRun{}
	if err := json.Unmarshal(out, &runs); err != nil {
		return nil, fmt.Errorf("parse gh run list: %w", err)
	}
	return runs, nil
}

// PRRuns lists Actions runs for a pull request's head branch.
func (s *Service) PRRuns(ctx context.Context, repo string, number, limit int) ([]WorkflowRun, error) {
	if err := checkRepo(repo); err != nil {
		return nil, err
	}
	if err := checkNumber(number); err != nil {
		return nil, err
	}
	out, err := gh(ctx, "pr", "view", strconv.Itoa(number), "--repo", repo, "--json", "headRefName")
	if err != nil {
		return nil, err
	}
	var pr struct {
		HeadRefName string `json:"headRefName"`
	}
	if err := json.Unmarshal(out, &pr); err != nil {
		return nil, fmt.Errorf("parse gh pr view: %w", err)
	}
	return s.BranchRuns(ctx, repo, pr.HeadRefName, limit)
}
