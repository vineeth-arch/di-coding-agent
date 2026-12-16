// Package github lists and clones the signed-in user's repositories through the local gh CLI.
package github

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

var (
	ErrNotInstalled = errors.New("GitHub CLI (gh) is not installed. Install it from https://cli.github.com, then run gh auth login in Terminal")
	ErrNotLoggedIn  = errors.New("GitHub CLI is not signed in. Run gh auth login in Terminal")
	ErrInvalidRepo  = errors.New("repository must look like owner/name")
	ErrConflict     = errors.New("a different folder already exists at the clone location")

	repoName = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9._-]*/[A-Za-z0-9_][A-Za-z0-9._-]*$`)
)

const cloneTimeout = 5 * time.Minute

type Repo struct {
	ID            int64  `json:"id"`
	FullName      string `json:"full_name"`
	DefaultBranch string `json:"default_branch"`
	Private       bool   `json:"private"`
	Archived      bool   `json:"archived"`
	HTMLURL       string `json:"html_url"`
}

type Service struct{}

func NewService() *Service { return &Service{} }

func gh(ctx context.Context, args ...string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, "gh", args...)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	switch {
	case errors.Is(err, exec.ErrNotFound):
		return nil, ErrNotInstalled
	case err != nil:
		return nil, fmt.Errorf("gh %s: %w: %s", args[0], err, strings.TrimSpace(stderr.String()))
	}
	return out, nil
}

// Login returns the signed-in GitHub login, or ErrNotInstalled / ErrNotLoggedIn.
func (s *Service) Login(ctx context.Context) (string, error) {
	out, err := gh(ctx, "api", "user", "--jq", ".login")
	if errors.Is(err, ErrNotInstalled) {
		return "", err
	}
	if login := strings.TrimSpace(string(out)); err == nil && login != "" {
		return login, nil
	}
	return "", ErrNotLoggedIn
}

func (s *Service) Repos(ctx context.Context) ([]Repo, error) {
	out, err := gh(ctx, "api", "--paginate", "user/repos?per_page=100&sort=pushed")
	if err != nil {
		return nil, err
	}
	var repos []Repo
	for dec := json.NewDecoder(bytes.NewReader(out)); ; {
		var page []Repo
		if err := dec.Decode(&page); err == io.EOF {
			return repos, nil
		} else if err != nil {
			return nil, err
		}
		repos = append(repos, page...)
	}
}

// Clone puts fullName in ~/Vibe Code/<name> and returns that path. An existing
// checkout of the same repository is reused.
func (s *Service) Clone(ctx context.Context, fullName string) (string, error) {
	if !repoName.MatchString(fullName) || strings.Contains(fullName, "..") {
		return "", ErrInvalidRepo
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	dest := filepath.Join(home, "Vibe Code", fullName[strings.IndexByte(fullName, '/')+1:])
	if _, err := os.Stat(dest); err == nil {
		out, _ := exec.CommandContext(ctx, "git", "-C", dest, "remote", "get-url", "origin").Output()
		remote := strings.ToLower(strings.TrimSuffix(strings.TrimSpace(string(out)), ".git"))
		want := strings.ToLower(fullName)
		if strings.HasSuffix(remote, "/"+want) || strings.HasSuffix(remote, ":"+want) {
			return dest, nil
		}
		return "", fmt.Errorf("%w: %s", ErrConflict, dest)
	}
	if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
		return "", err
	}
	ctx, cancel := context.WithTimeout(ctx, cloneTimeout)
	defer cancel()
	if _, err := gh(ctx, "repo", "clone", fullName, dest); err != nil {
		return "", err
	}
	return dest, nil
}
