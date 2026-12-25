package github

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

// IssueToPRInput drives the issue to PR flow. Without Execute it is a dry run.
type IssueToPRInput struct {
	Dir     string // local checkout
	Issue   int
	Execute bool
	Ready   bool // open a ready PR instead of the default draft
}

type IssuePRPlan struct {
	Repo   string `json:"repo"`
	Issue  int    `json:"issue"`
	Branch string `json:"branch"`
	Base   string `json:"base"`
	Title  string `json:"title"`
	Body   string `json:"body"`
	Draft  bool   `json:"draft"`
	DryRun bool   `json:"dry_run"`
	PRURL  string `json:"pr_url,omitempty"`
	Pushed bool   `json:"pushed"`
}

var nonSlug = regexp.MustCompile(`[^a-z0-9]+`)

// BranchName returns issue-<n>-<slug> with a bounded, git-safe slug.
func BranchName(n int, title string) string {
	slug := strings.Trim(nonSlug.ReplaceAllString(strings.ToLower(title), "-"), "-")
	if len(slug) > 40 {
		slug = strings.Trim(slug[:40], "-")
	}
	if slug == "" {
		return fmt.Sprintf("issue-%d", n)
	}
	return fmt.Sprintf("issue-%d-%s", n, slug)
}

func (s *Service) IssueToPR(ctx context.Context, in IssueToPRInput) (IssuePRPlan, error) {
	plan := IssuePRPlan{Issue: in.Issue, Draft: !in.Ready, DryRun: !in.Execute}
	if err := checkNumber(in.Issue); err != nil {
		return plan, err
	}
	if !filepath.IsAbs(in.Dir) {
		return plan, fmt.Errorf("%w: dir must be an absolute path", ErrInvalidInput)
	}
	if st, err := os.Stat(in.Dir); err != nil || !st.IsDir() {
		return plan, fmt.Errorf("%w: dir is not a directory", ErrInvalidInput)
	}
	out, err := run(ctx, in.Dir, "gh", "repo", "view", "--json", "nameWithOwner,defaultBranchRef")
	if err != nil {
		return plan, err
	}
	var repo struct {
		NameWithOwner    string `json:"nameWithOwner"`
		DefaultBranchRef struct {
			Name string `json:"name"`
		} `json:"defaultBranchRef"`
	}
	if err := json.Unmarshal(out, &repo); err != nil {
		return plan, fmt.Errorf("parse gh repo view: %w", err)
	}
	if err := checkRepo(repo.NameWithOwner); err != nil {
		return plan, err
	}
	if err := checkBranch(repo.DefaultBranchRef.Name); err != nil {
		return plan, err
	}
	issue, err := s.ViewIssue(ctx, repo.NameWithOwner, in.Issue)
	if err != nil {
		return plan, err
	}
	plan.Repo, plan.Base = repo.NameWithOwner, repo.DefaultBranchRef.Name
	plan.Branch = BranchName(in.Issue, issue.Title)
	plan.Title = fmt.Sprintf("Fixes #%d: %s", in.Issue, strings.TrimSpace(strings.Map(func(r rune) rune {
		if r < 0x20 || r == 0x7f {
			return ' '
		}
		return r
	}, issue.Title)))
	plan.Body = fmt.Sprintf("Closes #%d\n\n%s", in.Issue, issue.URL)
	if err := checkBranch(plan.Branch); err != nil {
		return plan, err
	}
	if !in.Execute {
		return plan, nil
	}
	// Execute: switch to (or create) the branch, push it, open the PR. Merging is never done here.
	if _, err := run(ctx, in.Dir, "git", "rev-parse", "--verify", "--quiet", "refs/heads/"+plan.Branch); err == nil {
		_, err = run(ctx, in.Dir, "git", "switch", plan.Branch)
		if err != nil {
			return plan, err
		}
	} else if _, err := run(ctx, in.Dir, "git", "switch", "-c", plan.Branch); err != nil {
		return plan, err
	}
	if _, err := run(ctx, in.Dir, "git", "push", "-u", "origin", plan.Branch); err != nil {
		return plan, err
	}
	plan.Pushed = true
	url, err := s.CreatePR(ctx, CreatePRInput{Repo: plan.Repo, Title: plan.Title, Body: plan.Body, Base: plan.Base, Head: plan.Branch, Draft: &plan.Draft})
	if err != nil {
		return plan, err
	}
	plan.PRURL = url
	plan.DryRun = false
	return plan, nil
}
