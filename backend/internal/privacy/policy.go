package privacy

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

const (
	policyFile = "private-mode.json"
	auditFile  = "private-mode-audit.jsonl"

	// LimitationText is the user-facing caveat shown wherever Private Mode is described.
	LimitationText = "Private Mode blocks remote models and remote MCP servers at launch and connect. It can't stop a local tool or CLI from making its own network calls."

	stdioWarning = "stdio MCP servers run as local processes that may make their own network calls; Jaz can't firewall third-party processes."
)

// Policy is the persisted Private Mode state.
type Policy struct {
	Enabled   bool      `json:"enabled"`
	UpdatedAt time.Time `json:"updatedAt"`
}

// Decision is the outcome of a policy check.
type Decision struct {
	Allowed bool   `json:"allowed"`
	Reason  string `json:"reason,omitempty"`
	Warning string `json:"warning,omitempty"`
}

// LaunchTarget describes an agent about to start.
type LaunchTarget struct {
	Agent    string `json:"agent"`
	Provider string `json:"provider"`
	BaseURL  string `json:"baseUrl"`
	Model    string `json:"model"`
}

// MCPTarget describes an MCP server about to connect.
type MCPTarget struct {
	Name      string `json:"name"`
	Transport string `json:"transport"`
	URL       string `json:"url"`
	Command   string `json:"command"`
}

// Service owns the policy file and audit log. It is safe for concurrent use.
type Service struct {
	mu     sync.RWMutex
	dir    string
	policy Policy
	audit  *auditLog
	now    func() time.Time
}

// New loads the policy from dir (the Jaz data directory). A missing file means
// Private Mode is off. A corrupt file fails closed: Private Mode is on.
func New(dir string) (*Service, error) {
	if strings.TrimSpace(dir) == "" {
		return nil, errors.New("privacy: data dir is required")
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	s := &Service{dir: dir, now: func() time.Time { return time.Now().UTC() }}
	s.audit = newAuditLog(filepath.Join(dir, auditFile), defaultMaxAuditBytes)
	data, err := os.ReadFile(filepath.Join(dir, policyFile))
	switch {
	case errors.Is(err, os.ErrNotExist):
	case err != nil:
		return nil, err
	default:
		if json.Unmarshal(data, &s.policy) != nil {
			s.policy = Policy{Enabled: true, UpdatedAt: s.now()}
		}
	}
	return s, nil
}

// Policy returns the current policy.
func (s *Service) Policy() Policy {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.policy
}

// Enabled reports whether Private Mode is on.
func (s *Service) Enabled() bool { return s.Policy().Enabled }

// SetEnabled persists the new state and audits the change when it differs.
func (s *Service) SetEnabled(enabled bool) (Policy, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	next := Policy{Enabled: enabled, UpdatedAt: s.now()}
	if err := writeFileAtomic(filepath.Join(s.dir, policyFile), next); err != nil {
		return s.policy, fmt.Errorf("privacy: save policy: %w", err)
	}
	changed := s.policy.Enabled != enabled
	s.policy = next
	if changed {
		kind := KindPolicyDisabled
		if enabled {
			kind = KindPolicyEnabled
		}
		s.audit.append(AuditEntry{Time: next.UpdatedAt, Kind: kind, Target: "private mode", Reason: "changed by user"})
	}
	return next, nil
}

// CheckAgentLaunch decides and records any denial in the audit log.
func (s *Service) CheckAgentLaunch(t LaunchTarget) Decision {
	d := s.PreviewAgentLaunch(t)
	if !d.Allowed {
		s.audit.append(AuditEntry{Time: s.now(), Kind: KindAgentLaunchDenied, Target: launchSummary(t), Reason: d.Reason})
	}
	return d
}

// CheckMCPConnect decides and records any denial in the audit log.
func (s *Service) CheckMCPConnect(t MCPTarget) Decision {
	d := s.PreviewMCPConnect(t)
	if !d.Allowed {
		s.audit.append(AuditEntry{Time: s.now(), Kind: KindMCPConnectDenied, Target: mcpSummary(t), Reason: d.Reason})
	}
	return d
}

// PreviewAgentLaunch decides without writing to the audit log.
func (s *Service) PreviewAgentLaunch(t LaunchTarget) Decision {
	if !s.Enabled() {
		return Decision{Allowed: true}
	}
	return evalLaunch(t)
}

// PreviewMCPConnect decides without writing to the audit log.
func (s *Service) PreviewMCPConnect(t MCPTarget) Decision {
	if !s.Enabled() {
		return Decision{Allowed: true}
	}
	return evalMCP(t)
}

// RecentAudit returns up to limit entries, newest first.
func (s *Service) RecentAudit(limit int) ([]AuditEntry, error) {
	return s.audit.recent(limit)
}

var localProviders = map[string]bool{"ollama": true, "lmstudio": true, "mlx": true}

func evalLaunch(t LaunchTarget) Decision {
	provider := strings.ToLower(strings.TrimSpace(t.Provider))
	if strings.TrimSpace(t.BaseURL) != "" {
		if loopbackURL(t.BaseURL) {
			return Decision{Allowed: true}
		}
		return deny("Private Mode is on: endpoint %s is not a local address, so prompts would leave this machine.", safeURL(t.BaseURL))
	}
	if localProviders[provider] {
		return Decision{Allowed: true}
	}
	switch {
	case provider != "":
		return deny("Private Mode is on: provider %q is a remote service. Choose a local provider (Ollama, LM Studio or MLX).", provider)
	case strings.TrimSpace(t.Agent) != "":
		return deny("Private Mode is on: agent %q uses a remote model by default. Choose a local provider (Ollama, LM Studio or MLX).", strings.TrimSpace(t.Agent))
	default:
		return deny("Private Mode is on: no local provider was specified. Choose Ollama, LM Studio or MLX.")
	}
}

func evalMCP(t MCPTarget) Decision {
	transport := strings.ToLower(strings.TrimSpace(t.Transport))
	if transport == "" {
		if strings.TrimSpace(t.URL) != "" {
			transport = "http"
		} else if strings.TrimSpace(t.Command) != "" {
			transport = "stdio"
		}
	}
	switch transport {
	case "stdio":
		return Decision{Allowed: true, Warning: stdioWarning}
	case "in_process", "in-process":
		return Decision{Allowed: true}
	case "http", "https", "sse", "streamable_http", "streamable-http", "streamable":
		if loopbackURL(t.URL) {
			return Decision{Allowed: true}
		}
		return deny("Private Mode is on: MCP server %q at %s is remote.", t.Name, safeURL(t.URL))
	default:
		return deny("Private Mode is on: MCP server %q uses an unrecognised transport %q.", t.Name, t.Transport)
	}
}

func deny(format string, args ...any) Decision {
	return Decision{Allowed: false, Reason: fmt.Sprintf(format, args...)}
}

func launchSummary(t LaunchTarget) string {
	parts := []string{"agent=" + t.Agent, "provider=" + t.Provider, "model=" + t.Model}
	if t.BaseURL != "" {
		parts = append(parts, "baseUrl="+safeURL(t.BaseURL))
	}
	return strings.Join(parts, " ")
}

func mcpSummary(t MCPTarget) string {
	parts := []string{"name=" + t.Name, "transport=" + t.Transport}
	if t.URL != "" {
		parts = append(parts, "url="+safeURL(t.URL))
	}
	if t.Command != "" {
		// Base name only: arguments and paths may embed secrets.
		parts = append(parts, "command="+filepath.Base(strings.Fields(t.Command + " x")[0]))
	}
	return strings.Join(parts, " ")
}

func writeFileAtomic(path string, v any) error {
	data, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".tmp-privacy-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Chmod(tmp.Name(), 0o600); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}
