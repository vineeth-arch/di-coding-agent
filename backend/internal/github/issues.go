package github

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"time"
)

type Author struct {
	Login string `json:"login"`
}

type Label struct {
	Name string `json:"name"`
}

type Issue struct {
	Number    int       `json:"number"`
	Title     string    `json:"title"`
	State     string    `json:"state"`
	URL       string    `json:"url"`
	Body      string    `json:"body,omitempty"`
	Author    Author    `json:"author"`
	Labels    []Label   `json:"labels"`
	Assignees []Author  `json:"assignees"`
	CreatedAt time.Time `json:"createdAt"`
	UpdatedAt time.Time `json:"updatedAt"`
}

type IssueFilter struct {
	State  string // open (default), closed, all
	Labels []string
	Limit  int // default 30, max 100
}

const issueFields = "number,title,state,url,author,labels,assignees,createdAt,updatedAt"

func checkState(state string, allowed ...string) (string, error) {
	if state == "" {
		return allowed[0], nil
	}
	for _, a := range allowed {
		if a == state {
			return state, nil
		}
	}
	return "", fmt.Errorf("%w: state %q", ErrInvalidInput, state)
}

func (s *Service) ListIssues(ctx context.Context, repo string, f IssueFilter) ([]Issue, error) {
	if err := checkRepo(repo); err != nil {
		return nil, err
	}
	state, err := checkState(f.State, "open", "closed", "all")
	if err != nil {
		return nil, err
	}
	limit, err := normalizeLimit(f.Limit)
	if err != nil {
		return nil, err
	}
	if err := checkLabels(f.Labels); err != nil {
		return nil, err
	}
	args := []string{"issue", "list", "--repo", repo, "--state", state, "--limit", strconv.Itoa(limit), "--json", issueFields}
	for _, l := range f.Labels {
		args = append(args, "--label="+l)
	}
	out, err := gh(ctx, args...)
	if err != nil {
		return nil, err
	}
	issues := []Issue{}
	if err := json.Unmarshal(out, &issues); err != nil {
		return nil, fmt.Errorf("parse gh issue list: %w", err)
	}
	return issues, nil
}

func (s *Service) ViewIssue(ctx context.Context, repo string, number int) (Issue, error) {
	var issue Issue
	if err := checkRepo(repo); err != nil {
		return issue, err
	}
	if err := checkNumber(number); err != nil {
		return issue, err
	}
	out, err := gh(ctx, "issue", "view", strconv.Itoa(number), "--repo", repo, "--json", issueFields+",body")
	if err != nil {
		return issue, err
	}
	if err := json.Unmarshal(out, &issue); err != nil {
		return issue, fmt.Errorf("parse gh issue view: %w", err)
	}
	issue.Body = scrub(issue.Body)
	return issue, nil
}
