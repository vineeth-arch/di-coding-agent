package github

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
)

var (
	ErrDirtyTree      = errors.New("the checkout has uncommitted changes")
	ErrBranchExists   = errors.New("the branch already exists locally or on origin")
	ErrNoCommits      = errors.New("the branch has no commits ahead of the base branch")
	ErrRemoteMismatch = errors.New("origin does not point at the GitHub repository")
	ErrNoWorktree     = errors.New("no worktree exists for this issue; prepare it first")
)

// PrepareInput drives step one of the issue to PR flow. Without Execute it is a dry run.
type PrepareInput struct {
	Dir     string // the project's checkout, resolved server side; never touched
	Issue   int
	Execute bool
}

// OpenPRInput drives step two: push the issue's worktree branch and open a draft PR.
type OpenPRInput struct {
	Dir   string
	Issue int
}

type IssuePRPlan struct {
	Repo     string `json:"repo"`
	Issue    int    `json:"issue"`
	Branch   string `json:"branch"`
	Base     string `json:"base"`
	Title    string `json:"title"`
	Body     string `json:"body"`
	Worktree string `json:"worktree"`
	Draft    bool   `json:"draft"`
	DryRun   bool   `json:"dry_run"`
	Pushed   bool   `json:"pushed"`
	Existing bool   `json:"existing_pr"`
	PRURL    string `json:"pr_url,omitempty"`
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

// WorktreeRoot is where issue worktrees live: <parent of repo>/.worktrees/<repo dir name>/<branch>.
func WorktreeRoot(dir string) string {
	return filepath.Join(filepath.Dir(dir), ".worktrees", filepath.Base(dir))
}

func (s *Service) lock(dir string) func() {
	m, _ := s.locks.LoadOrStore(dir, new(sync.Mutex))
	mu := m.(*sync.Mutex)
	mu.Lock()
	return mu.Unlock
}

// checkout validates dir and returns the resolved top level of its git working tree.
func checkout(ctx context.Context, dir string) (string, error) {
	if !filepath.IsAbs(dir) {
		return "", fmt.Errorf("%w: dir must be an absolute path", ErrInvalidInput)
	}
	real, err := filepath.EvalSymlinks(dir)
	if err != nil {
		return "", fmt.Errorf("%w: dir is not a directory", ErrInvalidInput)
	}
	if st, err := os.Stat(real); err != nil || !st.IsDir() {
		return "", fmt.Errorf("%w: dir is not a directory", ErrInvalidInput)
	}
	out, err := gitRun(ctx, real, "rev-parse", "--show-toplevel")
	if err != nil {
		return "", fmt.Errorf("%w: dir is not a git checkout", ErrInvalidInput)
	}
	top, err := filepath.EvalSymlinks(strings.TrimSpace(string(out)))
	if err != nil {
		return "", err
	}
	return top, nil
}

func repoAndBase(ctx context.Context, dir string) (repo, base string, err error) {
	out, err := run(ctx, dir, "gh", "repo", "view", "--json", "nameWithOwner,defaultBranchRef")
	if err != nil {
		return "", "", err
	}
	var v struct {
		NameWithOwner    string `json:"nameWithOwner"`
		DefaultBranchRef struct {
			Name string `json:"name"`
		} `json:"defaultBranchRef"`
	}
	if err := json.Unmarshal(out, &v); err != nil {
		return "", "", fmt.Errorf("parse gh repo view: %w", err)
	}
	if err := checkRepo(v.NameWithOwner); err != nil {
		return "", "", err
	}
	if err := checkBranch(v.DefaultBranchRef.Name); err != nil {
		return "", "", err
	}
	return v.NameWithOwner, v.DefaultBranchRef.Name, nil
}

func (s *Service) plan(ctx context.Context, dir string, n int) (IssuePRPlan, error) {
	plan := IssuePRPlan{Issue: n, Draft: true}
	repo, base, err := repoAndBase(ctx, dir)
	if err != nil {
		return plan, err
	}
	issue, err := s.ViewIssue(ctx, repo, n)
	if err != nil {
		return plan, err
	}
	title := strings.TrimSpace(strings.Map(func(r rune) rune {
		if r < 0x20 || r == 0x7f {
			return ' '
		}
		return r
	}, issue.Title))
	plan.Repo, plan.Base = repo, base
	plan.Branch = BranchName(n, issue.Title)
	plan.Title = fmt.Sprintf("Fixes #%d: %s", n, title)
	plan.Body = fmt.Sprintf("Closes #%d\n\n%s", n, issue.URL)
	plan.Worktree = filepath.Join(WorktreeRoot(dir), plan.Branch)
	return plan, checkBranch(plan.Branch)
}

// Prepare plans the issue branch and, with Execute, creates it in a fresh git worktree cut from
// origin/<base>. The user's own checkout is only read, never switched or modified.
func (s *Service) Prepare(ctx context.Context, in PrepareInput) (IssuePRPlan, error) {
	if err := checkNumber(in.Issue); err != nil {
		return IssuePRPlan{}, err
	}
	dir, err := checkout(ctx, in.Dir)
	if err != nil {
		return IssuePRPlan{}, err
	}
	plan, err := s.plan(ctx, dir, in.Issue)
	plan.DryRun = !in.Execute
	if err != nil || !in.Execute {
		return plan, err
	}
	defer s.lock(dir)()

	if out, err := gitRun(ctx, dir, "status", "--porcelain"); err != nil {
		return plan, err
	} else if strings.TrimSpace(string(out)) != "" {
		return plan, ErrDirtyTree
	}
	if _, err := gitRun(ctx, dir, "rev-parse", "--verify", "--quiet", "refs/heads/"+plan.Branch); err == nil {
		return plan, ErrBranchExists
	}
	if _, err := os.Lstat(plan.Worktree); err == nil {
		return plan, fmt.Errorf("%w: %s", ErrBranchExists, plan.Worktree)
	}
	remote, err := gitRun(ctx, dir, "ls-remote", "--heads", "origin", "refs/heads/"+plan.Branch)
	if err != nil {
		return plan, err
	}
	if strings.TrimSpace(string(remote)) != "" {
		return plan, ErrBranchExists
	}
	if _, err := gitRun(ctx, dir, "fetch", "origin", plan.Base); err != nil {
		return plan, err
	}
	if err := os.MkdirAll(filepath.Dir(plan.Worktree), 0o755); err != nil {
		return plan, err
	}
	if _, err := gitRun(ctx, dir, "worktree", "add", "--no-track", "-b", plan.Branch, plan.Worktree, "origin/"+plan.Base); err != nil {
		return plan, err
	}
	plan.DryRun = false
	return plan, nil
}

// findWorktree locates the worktree Prepare made for the issue by branch name, so a retitled
// issue still resolves.
func findWorktree(ctx context.Context, dir string, n int) (path, branch string, err error) {
	out, err := gitRun(ctx, dir, "worktree", "list", "--porcelain")
	if err != nil {
		return "", "", err
	}
	want := regexp.MustCompile(`^refs/heads/(issue-` + strconv.Itoa(n) + `(-[a-z0-9-]*)?)$`)
	root := WorktreeRoot(dir) + string(filepath.Separator)
	var cur string
	for _, line := range strings.Split(string(out), "\n") {
		switch {
		case strings.HasPrefix(line, "worktree "):
			cur = strings.TrimPrefix(line, "worktree ")
		case strings.HasPrefix(line, "branch "):
			if m := want.FindStringSubmatch(strings.TrimPrefix(line, "branch ")); m != nil && strings.HasPrefix(cur, root) {
				if path != "" {
					return "", "", fmt.Errorf("%w: more than one worktree for issue %d", ErrInvalidInput, n)
				}
				path, branch = cur, m[1]
			}
		}
	}
	if path == "" {
		return "", "", ErrNoWorktree
	}
	return path, branch, nil
}

func remoteMatches(url, repo string) bool {
	url = strings.ToLower(strings.TrimSuffix(strings.TrimSpace(url), ".git"))
	want := strings.ToLower(repo)
	return strings.HasSuffix(url, "/"+want) || strings.HasSuffix(url, ":"+want)
}

// OpenPR pushes the issue's worktree branch and opens a draft PR for it. It never merges.
func (s *Service) OpenPR(ctx context.Context, in OpenPRInput) (IssuePRPlan, error) {
	if err := checkNumber(in.Issue); err != nil {
		return IssuePRPlan{}, err
	}
	dir, err := checkout(ctx, in.Dir)
	if err != nil {
		return IssuePRPlan{}, err
	}
	plan, err := s.plan(ctx, dir, in.Issue)
	if err != nil {
		return plan, err
	}
	defer s.lock(dir)()

	wt, branch, err := findWorktree(ctx, dir, in.Issue)
	if err != nil {
		return plan, err
	}
	plan.Worktree, plan.Branch = wt, branch
	origin, err := gitRun(ctx, wt, "remote", "get-url", "origin")
	if err != nil {
		return plan, err
	}
	if !remoteMatches(string(origin), plan.Repo) {
		return plan, ErrRemoteMismatch
	}
	if _, err := gitRun(ctx, wt, "fetch", "origin", plan.Base); err != nil {
		return plan, err
	}
	ahead, err := gitRun(ctx, wt, "rev-list", "--count", "origin/"+plan.Base+"..refs/heads/"+branch)
	if err != nil {
		return plan, err
	}
	if strings.TrimSpace(string(ahead)) == "0" {
		return plan, ErrNoCommits
	}
	if _, err := gitFor(ctx, pushTimeout, wt, "push", "origin", "refs/heads/"+branch+":refs/heads/"+branch); err != nil {
		return plan, err
	}
	plan.Pushed = true
	out, err := gh(ctx, "pr", "list", "--repo", plan.Repo, "--head="+branch, "--state", "open", "--limit", "1", "--json", "number,url")
	if err != nil {
		return plan, err
	}
	var open []PullRequest
	if err := json.Unmarshal(out, &open); err != nil {
		return plan, fmt.Errorf("parse gh pr list: %w", err)
	}
	if len(open) > 0 {
		plan.Existing, plan.PRURL = true, open[0].URL
		return plan, nil
	}
	draft := true
	url, err := s.CreatePR(ctx, CreatePRInput{Repo: plan.Repo, Title: plan.Title, Body: plan.Body, Base: plan.Base, Head: branch, Draft: &draft})
	if err != nil {
		return plan, err
	}
	plan.PRURL = url
	return plan, nil
}
