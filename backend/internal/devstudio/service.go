package devstudio

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/gluonfield/jaz/backend/internal/diops"
	"github.com/gluonfield/jaz/backend/internal/storage"
)

const (
	settingsNamespace = "dicoding"
	proposalsKey      = "devstudio_proposals"
	auditKey          = "sanitized_audit_log"
	maxAuditEntries   = 200
)

var protectedSecurityPathFragments = []string{
	"internal/server/auth.go",
	"internal/acp/auth_",
	"internal/vault/",
	"internal/runtimeauth/",
	"internal/oauthbroker/",
	"main/secretstore.ts",
	"main/permissions.ts",
	"main/credentialencryption.ts",
	"native/keychain/",
	"entitlements.mac.plist",
}

type Service struct {
	repoDir string
	rootDir string
	store   storage.SettingsStorage
	now     func() time.Time
	mu      sync.Mutex
	ops     *diops.Late
}

func NewService(repoDir, rootDir string, store storage.SettingsStorage) *Service {
	return &Service{
		repoDir: repoDir,
		rootDir: rootDir,
		store:   store,
		now:     time.Now,
	}
}

func IsProtectedSecurityPath(path string) bool {
	norm := strings.ToLower(filepath.ToSlash(strings.TrimSpace(path)))
	for _, frag := range protectedSecurityPathFragments {
		if strings.Contains(norm, frag) {
			return true
		}
	}
	return false
}

func (s *Service) ProposeImprovement(ctx context.Context, req ImproveRequest) (ImprovementProposal, error) {
	desc := strings.TrimSpace(req.Description)
	if desc == "" {
		return ImprovementProposal{}, fmt.Errorf("improvement description is required")
	}

	now := s.now().UTC()
	id := fmt.Sprintf("imp_%d", now.UnixNano())
	agent := strings.TrimSpace(req.Agent)
	if agent == "" {
		agent = "codex"
	}

	prop := ImprovementProposal{
		ID:              id,
		Description:     desc,
		Agent:           agent,
		Status:          StatusDraft,
		AffectedModules: append([]string(nil), req.TargetPaths...),
		RequiresRebuild: !req.HotReloadOnly,
		CreatedAt:       now,
		UpdatedAt:       now,
	}

	// Enforce hard security guard before creating or activating self-modifications.
	for _, p := range req.TargetPaths {
		if IsProtectedSecurityPath(p) {
			prop.Status = StatusBlockedSecurity
			prop.BlockedReason = fmt.Sprintf("Autonomous self-modification of security/auth/credential path %q is prohibited.", p)
			s.saveProposal(prop)
			s.RecordAudit("devstudio", "propose_blocked_security", p, "blocked")
			return prop, nil
		}
	}

	repoDir := s.RepoDir(ctx)
	if repoDir == "" {
		return ImprovementProposal{}, ErrRepoUnset
	}
	{
		if head, err := gitOutput(ctx, repoDir, "rev-parse", "HEAD"); err == nil {
			prop.RollbackRef = head
		}
		branch := "devstudio/" + id
		wtDir := filepath.Join(s.rootDir, "devstudio-worktrees", id)
		if err := os.MkdirAll(filepath.Dir(wtDir), 0o755); err == nil {
			if _, err := gitOutput(ctx, repoDir, "worktree", "add", "-b", branch, wtDir); err == nil {
				prop.WorktreePath = wtDir
				prop.WorktreeBranch = branch
			}
		}
	}

	prop.Status = StatusAwaitingApproval
	prop.UpdatedAt = s.now().UTC()
	s.saveProposal(prop)
	s.RecordAudit("devstudio", "propose_improvement", id, "awaiting_approval")
	return prop, nil
}

func (s *Service) ApproveProposal(ctx context.Context, id string) (ImprovementProposal, error) {
	proposals := s.ListProposals()
	for i := range proposals {
		if proposals[i].ID == id {
			if proposals[i].Status == StatusBlockedSecurity {
				return proposals[i], fmt.Errorf("cannot approve security-blocked proposal %q", id)
			}
			proposals[i].Status = StatusApproved
			proposals[i].UpdatedAt = s.now().UTC()
			s.saveAllProposals(proposals)
			s.RecordAudit("user", "approve_improvement", id, "approved")
			return proposals[i], nil
		}
	}
	return ImprovementProposal{}, fmt.Errorf("proposal %q not found", id)
}

func (s *Service) RollbackProposal(ctx context.Context, id string) (ImprovementProposal, error) {
	proposals := s.ListProposals()
	for i := range proposals {
		if proposals[i].ID == id {
			if proposals[i].WorktreePath != "" && s.repoDir != "" {
				_, _ = gitOutput(ctx, s.repoDir, "worktree", "remove", "--force", proposals[i].WorktreePath)
			}
			proposals[i].Status = StatusRolledBack
			proposals[i].UpdatedAt = s.now().UTC()
			s.saveAllProposals(proposals)
			s.RecordAudit("user", "rollback_improvement", id, "rolled_back")
			return proposals[i], nil
		}
	}
	return ImprovementProposal{}, fmt.Errorf("proposal %q not found", id)
}

func (s *Service) ListProposals() []ImprovementProposal {
	if s.store == nil {
		return nil
	}
	setting, err := s.store.LoadSetting(settingsNamespace, proposalsKey)
	if err != nil {
		return nil
	}
	var out []ImprovementProposal
	_ = json.Unmarshal(setting.Value, &out)
	return out
}

func (s *Service) saveProposal(p ImprovementProposal) {
	all := s.ListProposals()
	all = append(all, p)
	s.saveAllProposals(all)
}

func (s *Service) saveAllProposals(all []ImprovementProposal) {
	if s.store == nil {
		return
	}
	raw, _ := json.Marshal(all)
	_, _ = s.store.SaveSetting(settingsNamespace, proposalsKey, raw)
}

func (s *Service) RecordAudit(actor, action, target, outcome string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	entries := s.AuditLog()
	entries = append(entries, AuditEntry{
		Timestamp: s.now().UTC(),
		Actor:     actor,
		Action:    action,
		Target:    target,
		Outcome:   outcome,
	})
	if len(entries) > maxAuditEntries {
		entries = entries[len(entries)-maxAuditEntries:]
	}
	if s.store != nil {
		raw, _ := json.Marshal(entries)
		_, _ = s.store.SaveSetting(settingsNamespace, auditKey, raw)
	}
}

func (s *Service) AuditLog() []AuditEntry {
	if s.store == nil {
		return nil
	}
	setting, err := s.store.LoadSetting(settingsNamespace, auditKey)
	if err != nil {
		return nil
	}
	var out []AuditEntry
	_ = json.Unmarshal(setting.Value, &out)
	return out
}

func (s *Service) RolePresets() []RolePreset {
	return []RolePreset{
		{ID: "project-manager", Name: "Project Manager", Role: "Project Manager", Instructions: "Break objectives into milestones, coordinate agent handoffs, and enforce acceptance criteria.", PreferredModel: "claude", FallbackModel: "codex", AllowedTools: []string{"threads", "projects", "tasks"}, MemoryScope: "project", RequiresApproval: true},
		{ID: "software-architect", Name: "Software Architect", Role: "Software Architect", Instructions: "Design decoupled contracts, review module boundaries, and preserve backward compatibility.", PreferredModel: "codex", FallbackModel: "claude", AllowedTools: []string{"read", "git", "diagrams"}, MemoryScope: "architecture", RequiresApproval: true},
		{ID: "frontend-developer", Name: "Frontend Developer", Role: "Frontend Developer", Instructions: "Build accessible, responsive React + Tailwind interfaces with reduced-motion support.", PreferredModel: "claude", FallbackModel: "codex", AllowedTools: []string{"files", "bun", "browser"}, MemoryScope: "project", RequiresApproval: false},
		{ID: "backend-developer", Name: "Backend Developer", Role: "Backend Developer", Instructions: "Implement minimal, idiomatic Go services, SQLite queries, and protocol-clean HTTP handlers.", PreferredModel: "codex", FallbackModel: "claude", AllowedTools: []string{"files", "go", "git"}, MemoryScope: "project", RequiresApproval: false},
		{ID: "ui-ux-designer", Name: "UI/UX Designer", Role: "UI/UX Designer", Instructions: "Refine studio typography, spacing, contrast, and 13-inch MacBook Air ergonomics.", PreferredModel: "claude", FallbackModel: "antigravity", AllowedTools: []string{"browser", "canvas"}, MemoryScope: "project", RequiresApproval: false},
		{ID: "qa-engineer", Name: "QA Engineer", Role: "QA Engineer", Instructions: "Write non-fake integration tests, verify edge cases, and validate packaged builds.", PreferredModel: "codex", FallbackModel: "opencode", AllowedTools: []string{"tests", "browser", "git"}, MemoryScope: "project", RequiresApproval: false},
		{ID: "code-reviewer", Name: "Code Reviewer", Role: "Code Reviewer", Instructions: "Audit diffs for security, duplication, contract mismatches, and missing error paths.", PreferredModel: "claude", FallbackModel: "codex", AllowedTools: []string{"git", "read"}, MemoryScope: "architecture", RequiresApproval: false},
		{ID: "devops-assistant", Name: "DevOps Assistant", Role: "DevOps Assistant", Instructions: "Verify build scripts, packaging, and local tooling without modifying production systems.", PreferredModel: "codex", FallbackModel: "ollama", AllowedTools: []string{"shell", "docker"}, MemoryScope: "project", RequiresApproval: true},
		{ID: "research-agent", Name: "Research Agent", Role: "Research Agent", Instructions: "Gather documentation, repository references, and citations accurately.", PreferredModel: "antigravity", FallbackModel: "claude", AllowedTools: []string{"web", "context7"}, MemoryScope: "session", RequiresApproval: false},
		{ID: "documentation-agent", Name: "Documentation Agent", Role: "Documentation Agent", Instructions: "Maintain ARCHITECTURE.md, HANDOFF.md, BUILD_STATUS.md, and user guides.", PreferredModel: "ollama", FallbackModel: "claude", AllowedTools: []string{"files", "markdown"}, MemoryScope: "project", RequiresApproval: false},
		{ID: "business-analyst", Name: "Business Analyst", Role: "Business Analyst", Instructions: "Align Design Insaeit client requirements, deliverables, and project memory scopes.", PreferredModel: "claude", FallbackModel: "antigravity", AllowedTools: []string{"memory", "crm", "tasks"}, MemoryScope: "business", RequiresApproval: true},
	}
}

func (s *Service) DiscoverDevIntegrations() []DevIntegrationStatus {
	checks := []struct {
		id, name, bin, method string
	}{
		{"git", "Git", "git", "cli"},
		{"github", "GitHub CLI", "gh", "cli"},
		{"supabase", "Supabase CLI", "supabase", "cli"},
		{"vercel", "Vercel CLI", "vercel", "cli"},
		{"cloudflare", "Cloudflare Wrangler", "wrangler", "cli"},
		{"railway", "Railway CLI", "railway", "cli"},
		{"docker", "Docker", "docker", "cli"},
		{"playwright", "Playwright", "playwright", "mcp"},
		{"python", "Python 3", "python3", "cli"},
		{"node", "Node.js", "node", "cli"},
		{"ssh", "SSH Client", "ssh", "cli"},
	}
	out := make([]DevIntegrationStatus, 0, len(checks)+2)
	for _, c := range checks {
		path, err := exec.LookPath(c.bin)
		detail := "not found in PATH"
		if err == nil {
			detail = path
		}
		out = append(out, DevIntegrationStatus{
			ID:        c.id,
			Name:      c.name,
			Method:    c.method,
			Available: err == nil,
			Detail:    detail,
		})
	}
	home, _ := os.UserHomeDir()
	_, sshCfgErr := os.Stat(filepath.Join(home, ".ssh", "config"))
	out = append(out, DevIntegrationStatus{
		ID:        "ssh-profiles",
		Name:      "SSH Profiles (~/.ssh/config)",
		Method:    "config",
		Available: sshCfgErr == nil,
		Detail:    "Explicit permission required before connecting",
	})
	return out
}

func isGitRepo(ctx context.Context, dir string) bool {
	_, err := gitOutput(ctx, dir, "rev-parse", "--is-inside-work-tree")
	return err == nil
}

func gitOutput(ctx context.Context, dir string, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, "git", append([]string{"-C", dir}, args...)...)
	out, err := cmd.CombinedOutput()
	return strings.TrimSpace(string(out)), err
}
