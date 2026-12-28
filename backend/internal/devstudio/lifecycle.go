package devstudio

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/gluonfield/jaz/backend/internal/storage"
)

func (s *Service) ListProposals() []ImprovementProposal {
	s.mu.Lock()
	defer s.mu.Unlock()
	all, _ := s.loadProposals()
	return all
}

func (s *Service) loadProposals() ([]ImprovementProposal, error) {
	if s.store == nil {
		return nil, errors.New("proposal storage unavailable")
	}
	setting, err := s.store.LoadSetting(settingsNamespace, proposalsKey)
	if errors.Is(err, storage.ErrSettingNotFound) {
		return []ImprovementProposal{}, nil
	}
	if err != nil {
		return nil, err
	}
	var all []ImprovementProposal
	err = json.Unmarshal(setting.Value, &all)
	return all, err
}

func (s *Service) saveProposal(p ImprovementProposal) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	all, err := s.loadProposals()
	if err != nil {
		return err
	}
	found := false
	for i := range all {
		if all[i].ID == p.ID {
			all[i] = p
			found = true
			break
		}
	}
	if !found {
		all = append(all, p)
	}
	raw, err := json.Marshal(all)
	if err != nil {
		return err
	}
	_, err = s.store.SaveSetting(settingsNamespace, proposalsKey, raw)
	return err
}

func (s *Service) proposal(id string) (ImprovementProposal, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	all, err := s.loadProposals()
	if err != nil {
		return ImprovementProposal{}, err
	}
	for _, p := range all {
		if p.ID == id {
			return p, nil
		}
	}
	return ImprovementProposal{}, fmt.Errorf("proposal %q not found", id)
}

func (s *Service) failure(p ImprovementProposal, err error) (ImprovementProposal, error) {
	p.Status = StatusFailed
	p.FailureReason = err.Error()
	p.UpdatedAt = s.now().UTC()
	return p, errors.Join(err, s.saveProposal(p))
}

func (s *Service) ProposeImprovement(ctx context.Context, req ImproveRequest) (ImprovementProposal, error) {
	s.opMu.Lock()
	defer s.opMu.Unlock()
	req.Description = strings.TrimSpace(req.Description)
	if req.Description == "" {
		return ImprovementProposal{}, errors.New("improvement description is required")
	}
	now := s.now().UTC()
	p := ImprovementProposal{ID: fmt.Sprintf("imp_%d", now.UnixNano()), Description: req.Description, Agent: strings.TrimSpace(req.Agent), Status: StatusDraft, AffectedModules: req.TargetPaths, RequiresRebuild: !req.HotReloadOnly, CreatedAt: now, UpdatedAt: now}
	if p.Agent == "" {
		p.Agent = "codex"
	}
	for _, path := range req.TargetPaths {
		if IsProtectedSecurityPath(path) {
			p.Status = StatusBlockedSecurity
			p.BlockedReason = "Security/auth/credential changes are prohibited: " + path
			return p, s.saveProposal(p)
		}
	}
	repo := s.RepoDir(ctx)
	if repo == "" {
		return p, ErrRepoUnset
	}
	var err error
	p.RollbackRef, err = gitOutput(ctx, repo, "rev-parse", "HEAD")
	if err != nil {
		return s.failure(p, err)
	}
	p.WorktreeBranch = "devstudio/" + p.ID
	p.WorktreePath = filepath.Join(s.rootDir, "devstudio-worktrees", p.ID)
	if err = os.MkdirAll(filepath.Dir(p.WorktreePath), 0755); err != nil {
		return s.failure(p, err)
	}
	if out, err := gitOutput(ctx, repo, "worktree", "add", "-b", p.WorktreeBranch, p.WorktreePath); err != nil {
		return s.failure(p, fmt.Errorf("create worktree: %s: %w", out, err))
	}
	p.Status = StatusAwaitingApproval
	return p, s.saveProposal(p)
}

func (s *Service) ApproveProposal(ctx context.Context, id string) (ImprovementProposal, error) {
	s.opMu.Lock()
	defer s.opMu.Unlock()
	p, err := s.proposal(id)
	if err != nil {
		return p, err
	}
	if p.Status != StatusAwaitingApproval {
		return p, errors.New("only an awaiting-approval proposal can start")
	}
	if s.ops == nil {
		return s.failure(p, errors.New("Design Insaeit Agent thread operations unavailable"))
	}
	p.Status = StatusRunning
	p.UpdatedAt = s.now().UTC()
	if err := s.saveProposal(p); err != nil {
		return p, err
	}
	prompt := "Implement this approved improvement in the isolated worktree only. Do not merge, push, install, deploy, or modify security/auth/credential files. Leave changes for Developer Studio review. Run relevant tests.\n\n" + p.Description
	p.ThreadID, err = s.ops.CreateLocalThread(ctx, p.WorktreePath, p.Agent, "Developer Studio: "+p.ID, prompt)
	if err != nil {
		return s.failure(p, fmt.Errorf("start Design Insaeit Agent thread: %w", err))
	}
	return p, s.saveProposal(p)
}

func (s *Service) turnFinished(id string, failed bool) {
	s.opMu.Lock()
	defer s.opMu.Unlock()
	for _, p := range s.ListProposals() {
		if p.ThreadID != id || p.Status != StatusRunning {
			continue
		}
		p.RunFinished = true
		p.UpdatedAt = s.now().UTC()
		if failed {
			p.Status = StatusFailed
			p.FailureReason = "Design Insaeit Agent execution failed; inspect the linked thread"
		}
		_ = s.saveProposal(p)
	}
}

func (s *Service) RollbackProposal(ctx context.Context, id string) (ImprovementProposal, error) {
	s.opMu.Lock()
	defer s.opMu.Unlock()
	p, err := s.proposal(id)
	if err != nil {
		return p, err
	}
	if p.Status == StatusRunning && !p.RunFinished {
		return p, errors.New("stop the Design Insaeit Agent thread and wait for completion before discarding")
	}
	if p.Status == StatusRolledBack {
		return p, errors.New("proposal is already discarded")
	}
	if p.Status == StatusActivated {
		if s.activator == nil {
			return p, errors.New("build rollback unavailable")
		}
		if err := s.activator.Rollback(ctx, p.ActivatedRef); err != nil {
			p.FailureReason = err.Error()
			return p, errors.Join(err, s.saveProposal(p))
		}
	}
	p.Status = StatusRolledBack
	p.UpdatedAt = s.now().UTC()
	return p, s.saveProposal(p)
}
