package github

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"time"
)

type PullRequest struct {
	Number      int       `json:"number"`
	Title       string    `json:"title"`
	State       string    `json:"state"`
	IsDraft     bool      `json:"isDraft"`
	HeadRefName string    `json:"headRefName"`
	BaseRefName string    `json:"baseRefName"`
	URL         string    `json:"url"`
	Author      Author    `json:"author"`
	CreatedAt   time.Time `json:"createdAt"`
	UpdatedAt   time.Time `json:"updatedAt"`
}

type PRFilter struct {
	State string // open (default), closed, merged, all
	Limit int
}

type CreatePRInput struct {
	Repo  string
	Title string
	Body  string
	Base  string
	Head  string
	Draft *bool // nil means draft
}

const prFields = "number,title,state,isDraft,headRefName,baseRefName,url,author,createdAt,updatedAt"

func (s *Service) ListPRs(ctx context.Context, repo string, f PRFilter) ([]PullRequest, error) {
	if err := checkRepo(repo); err != nil {
		return nil, err
	}
	state, err := checkState(f.State, "open", "closed", "merged", "all")
	if err != nil {
		return nil, err
	}
	limit, err := normalizeLimit(f.Limit)
	if err != nil {
		return nil, err
	}
	out, err := gh(ctx, "pr", "list", "--repo", repo, "--state", state, "--limit", strconv.Itoa(limit), "--json", prFields)
	if err != nil {
		return nil, err
	}
	prs := []PullRequest{}
	if err := json.Unmarshal(out, &prs); err != nil {
		return nil, fmt.Errorf("parse gh pr list: %w", err)
	}
	return prs, nil
}

// CreatePR opens a pull request (draft unless Draft is explicitly false) and returns its URL.
// It never merges.
func (s *Service) CreatePR(ctx context.Context, in CreatePRInput) (string, error) {
	if err := checkRepo(in.Repo); err != nil {
		return "", err
	}
	if err := checkTitle(in.Title); err != nil {
		return "", err
	}
	if err := checkBody(in.Body); err != nil {
		return "", err
	}
	if err := checkBranch(in.Base); err != nil {
		return "", err
	}
	if err := checkBranch(in.Head); err != nil {
		return "", err
	}
	args := []string{"pr", "create", "--repo", in.Repo, "--title=" + in.Title, "--body=" + in.Body, "--base=" + in.Base, "--head=" + in.Head}
	if in.Draft == nil || *in.Draft {
		args = append(args, "--draft")
	}
	out, err := gh(ctx, args...)
	if err != nil {
		return "", err
	}
	lines := strings.Split(strings.TrimSpace(string(out)), "\n")
	url := strings.TrimSpace(lines[len(lines)-1])
	if !strings.HasPrefix(url, "https://") {
		return "", fmt.Errorf("gh pr create returned no pull request URL")
	}
	return scrub(url), nil
}
