package github

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"regexp"
	"strconv"
	"strings"
)

var (
	ErrNoPR = errors.New("this thread's branch has no pull request")

	prURL  = regexp.MustCompile(`^https://[^/\s]+/([^/\s]+/[^/\s]+)/pull/[0-9]+$`)
	jobURL = regexp.MustCompile(`/actions/runs/[0-9]+/job/([0-9]+)`)
)

type PRRef struct {
	Repo   string
	Number int
	URL    string
	State  string // OPEN, CLOSED, MERGED
}

type PRStatus struct {
	State     string
	Mergeable string // MERGEABLE, CONFLICTING, UNKNOWN
	Head      string
	Failed    []FailedCheck // finished as failed on Head
	Running   bool          // Actions jobs on Head have yet to finish
}

type FailedCheck struct {
	Name  string
	URL   string
	JobID int64 // 0 when the check is not an Actions job
}

// PRFeedback is a comment or review. Its text and names are untrusted.
type PRFeedback struct {
	ID               string
	Author           string
	Association      string
	Bot              bool
	ChangesRequested bool
	Path             string
	Body             string
}

// CurrentPR finds the pull request of the branch checked out in dir.
func (s *Service) CurrentPR(ctx context.Context, dir string) (PRRef, error) {
	out, err := run(ctx, dir, "gh", "pr", "view", "--json", "number,url,state")
	if err != nil {
		if strings.Contains(err.Error(), "no pull requests found") {
			return PRRef{}, ErrNoPR
		}
		return PRRef{}, err
	}
	var pr struct {
		Number     int
		URL, State string
	}
	if err := json.Unmarshal(out, &pr); err != nil {
		return PRRef{}, fmt.Errorf("parse gh pr view: %w", err)
	}
	m := prURL.FindStringSubmatch(pr.URL)
	if m == nil {
		return PRRef{}, fmt.Errorf("gh pr view returned an unexpected URL")
	}
	if err := errors.Join(checkRepo(m[1]), checkNumber(pr.Number)); err != nil {
		return PRRef{}, err
	}
	return PRRef{Repo: m[1], Number: pr.Number, URL: pr.URL, State: pr.State}, nil
}

func (s *Service) PRStatus(ctx context.Context, repo string, number int) (PRStatus, error) {
	if err := errors.Join(checkRepo(repo), checkNumber(number)); err != nil {
		return PRStatus{}, err
	}
	out, err := gh(ctx, "pr", "view", strconv.Itoa(number), "--repo", repo, "--json", "state,mergeable,headRefOid,statusCheckRollup")
	if err != nil {
		return PRStatus{}, err
	}
	var pr struct {
		State, Mergeable, HeadRefOid string
		// CheckRun entries carry name/conclusion/detailsUrl, StatusContext
		// entries context/state/targetUrl.
		StatusCheckRollup []struct {
			Name, Status, Conclusion, DetailsURL string
			Context, State, TargetURL            string
		}
	}
	if err := json.Unmarshal(out, &pr); err != nil {
		return PRStatus{}, fmt.Errorf("parse gh pr view: %w", err)
	}
	status := PRStatus{State: pr.State, Mergeable: pr.Mergeable, Head: pr.HeadRefOid}
	for _, c := range pr.StatusCheckRollup {
		switch {
		// A job that waits for a person's approval is not running.
		case (c.Status == "QUEUED" || c.Status == "IN_PROGRESS") && jobURL.MatchString(c.DetailsURL):
			status.Running = true
		case c.Status == "COMPLETED" && (c.Conclusion == "FAILURE" || c.Conclusion == "TIMED_OUT" || c.Conclusion == "STARTUP_FAILURE"):
			check := FailedCheck{Name: c.Name, URL: c.DetailsURL}
			if m := jobURL.FindStringSubmatch(c.DetailsURL); m != nil {
				check.JobID, _ = strconv.ParseInt(m[1], 10, 64)
			}
			status.Failed = append(status.Failed, check)
		case c.State == "FAILURE" || c.State == "ERROR":
			status.Failed = append(status.Failed, FailedCheck{Name: c.Context, URL: c.TargetURL})
		}
	}
	return status, nil
}

// PRFeedback lists the conversation comments, line comments, and the reviews
// that ask for changes or say something.
func (s *Service) PRFeedback(ctx context.Context, repo string, number int) ([]PRFeedback, error) {
	if err := errors.Join(checkRepo(repo), checkNumber(number)); err != nil {
		return nil, err
	}
	var all []PRFeedback
	for _, source := range []struct{ kind, path string }{
		{"comment", "issues/%d/comments"},
		{"line", "pulls/%d/comments"},
		{"review", "pulls/%d/reviews"},
	} {
		out, err := gh(ctx, "api", "--paginate", "repos/"+repo+"/"+fmt.Sprintf(source.path, number)+"?per_page=100")
		if err != nil {
			return nil, err
		}
		for dec := json.NewDecoder(bytes.NewReader(out)); ; {
			var page []struct {
				ID                int64
				Body, State, Path string
				Line              int
				Association       string `json:"author_association"`
				User              struct{ Login, Type string }
			}
			if err := dec.Decode(&page); err == io.EOF {
				break
			} else if err != nil {
				return nil, fmt.Errorf("parse gh api: %w", err)
			}
			for _, c := range page {
				changes := c.State == "CHANGES_REQUESTED"
				if source.kind == "review" && !changes && (c.State != "COMMENTED" || c.Body == "") {
					continue
				}
				if c.Line > 0 {
					c.Path += ":" + strconv.Itoa(c.Line)
				}
				all = append(all, PRFeedback{
					ID: source.kind + ":" + strconv.FormatInt(c.ID, 10), Author: c.User.Login, Association: c.Association,
					Bot: c.User.Type == "Bot", ChangesRequested: changes, Path: c.Path, Body: c.Body,
				})
			}
		}
	}
	return all, nil
}

// FailedLog returns the log of an Actions job's failed steps.
func (s *Service) FailedLog(ctx context.Context, repo string, jobID int64) (string, error) {
	if err := checkRepo(repo); err != nil {
		return "", err
	}
	out, err := gh(ctx, "run", "view", "--repo", repo, "--job", strconv.FormatInt(jobID, 10), "--log-failed")
	return scrub(string(out)), err
}
