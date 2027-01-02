package privacy

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"
)

const (
	policyFile = "private-mode.json"
	auditFile  = "private-mode-audit.jsonl"

	// LimitationText is the user-facing caveat shown wherever Private Mode is described.
	LimitationText = "Private Mode blocks remote models and remote MCP servers at launch and connect. It can't stop a local tool or CLI from making its own network calls. Turning it on doesn't close connections or stop agents that are already running. CLI agents such as Codex or Claude may still contact their own services for sign-in and model lists."

	stdioWarning = "stdio MCP servers run as local processes that may make their own network calls; Design Insaeit Agent can't firewall third-party processes."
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
	// BaseURLResolved tells the policy that the caller looked up the effective
	// endpoint and BaseURL is final (empty means none). When false, an empty
	// BaseURL just means "unknown".
	BaseURLResolved bool `json:"baseUrlResolved"`
}

// MCPTarget describes an MCP server about to connect.
type MCPTarget struct {
	Name      string `json:"name"`
	Transport string `json:"transport"`
	URL       string `json:"url"`
	Command   string `json:"command"`
}

// Service owns the policy file and audit log. It is safe for concurrent use.
// A nil *Service is valid and fails closed: it behaves as enabled.
type Service struct {
	mu      sync.RWMutex
	dir     string
	policy  Policy
	corrupt bool // policy file was unreadable or invalid at load; next PUT is always audited
	audit   *auditLog
	now     func() time.Time
}

// New loads the policy from dir (the Jaz data directory). A missing file means
// Private Mode is off. Anything else wrong with it (unreadable, undecodable,
// or lacking an explicit "enabled" boolean) fails closed: the returned Service
// is enabled, and read errors are also returned so the caller can log them.
func New(dir string) (*Service, error) {
	if strings.TrimSpace(dir) == "" {
		return nil, errors.New("privacy: data dir is required")
	}
	s := &Service{dir: dir, now: func() time.Time { return time.Now().UTC() }}
	s.audit = newAuditLog(filepath.Join(dir, auditFile), defaultMaxAuditBytes)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		s.failClosed()
		return s, err
	}
	data, err := os.ReadFile(filepath.Join(dir, policyFile))
	switch {
	case errors.Is(err, os.ErrNotExist):
	case err != nil:
		s.failClosed()
		return s, err
	default:
		var raw struct {
			Enabled   *bool     `json:"enabled"`
			UpdatedAt time.Time `json:"updatedAt"`
		}
		if json.Unmarshal(data, &raw) != nil || raw.Enabled == nil {
			s.failClosed()
		} else {
			s.policy = Policy{Enabled: *raw.Enabled, UpdatedAt: raw.UpdatedAt}
		}
	}
	return s, nil
}

func (s *Service) failClosed() {
	s.policy = Policy{Enabled: true, UpdatedAt: s.now()}
	s.corrupt = true
}

// Policy returns the current policy. A nil Service reports enabled.
func (s *Service) Policy() Policy {
	if s == nil {
		return Policy{Enabled: true}
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.policy
}

// Enabled reports whether Private Mode is on. A nil Service is on.
func (s *Service) Enabled() bool { return s.Policy().Enabled }

// SetEnabled persists the new state and audits the change when it differs, or
// always when the previous policy file was corrupt.
func (s *Service) SetEnabled(enabled bool) (Policy, error) {
	if s == nil {
		return Policy{Enabled: true}, errors.New("privacy: service unavailable")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	next := Policy{Enabled: enabled, UpdatedAt: s.now()}
	if err := writeFileAtomic(filepath.Join(s.dir, policyFile), next); err != nil {
		return s.policy, fmt.Errorf("privacy: save policy: %w", err)
	}
	changed := s.policy.Enabled != enabled || s.corrupt
	s.policy, s.corrupt = next, false
	if changed {
		kind := KindPolicyDisabled
		if enabled {
			kind = KindPolicyEnabled
		}
		s.audit.append(AuditEntry{Time: next.UpdatedAt, Kind: kind, Target: "private mode", Reason: "changed by user"})
	}
	return next, nil
}

func (s *Service) record(e AuditEntry) {
	if s == nil || s.audit == nil {
		return
	}
	e.Time = s.now()
	s.audit.append(e)
}

// CheckAgentLaunch decides and records any denial in the audit log.
func (s *Service) CheckAgentLaunch(t LaunchTarget) Decision {
	d := s.PreviewAgentLaunch(t)
	if !d.Allowed {
		s.record(AuditEntry{Kind: KindAgentLaunchDenied, Target: launchSummary(t), Reason: d.Reason})
	}
	return d
}

// CheckMCPConnect decides and records any denial in the audit log.
func (s *Service) CheckMCPConnect(t MCPTarget) Decision {
	d := s.PreviewMCPConnect(t)
	if !d.Allowed {
		s.record(AuditEntry{Kind: KindMCPConnectDenied, Target: mcpSummary(t), Reason: d.Reason})
	}
	return d
}

// CheckRedirect is an http.Client.CheckRedirect function. While Private Mode
// is on it refuses any redirect to a non-loopback host (an allowed local
// server must not bounce the client to a remote one) and audits the denial.
func (s *Service) CheckRedirect(req *http.Request, via []*http.Request) error {
	if len(via) >= 10 {
		return errors.New("stopped after 10 redirects")
	}
	if !s.Enabled() {
		return nil
	}
	if req == nil || req.URL == nil || !loopbackURL(req.URL.String(), false) {
		target := "to=(unknown)"
		if req != nil && req.URL != nil {
			target = "to=" + safeURL(req.URL.String())
		}
		if len(via) > 0 && via[len(via)-1] != nil && via[len(via)-1].URL != nil {
			target = "from=" + safeURL(via[len(via)-1].URL.String()) + " " + target
		}
		reason := clean("Private Mode is on: redirect to a non-local address was blocked.")
		s.record(AuditEntry{Kind: KindRedirectDenied, Target: target, Reason: reason})
		return errors.New(reason)
	}
	return nil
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
	if s == nil || s.audit == nil {
		return nil, nil
	}
	return s.audit.recent(limit)
}

var localProviders = map[string]bool{"ollama": true, "lmstudio": true, "mlx": true}

// evalLaunch design choices:
//   - A loopback BaseURL is allowed whatever the provider id says: it is a
//     local proxy or gateway, and nothing leaves the machine at launch.
//   - A non-loopback BaseURL is always denied, even for a local provider id
//     (a remote Ollama is still remote).
//   - A local provider id with no BaseURL is allowed only when the caller says
//     the BaseURL is unknown (BaseURLResolved false); that is allowed with a
//     Warning because the provider's own default could not be verified. If the
//     caller resolved the endpoint and found none, it is denied (fail closed).
func evalLaunch(t LaunchTarget) Decision {
	provider := strings.ToLower(strings.TrimSpace(t.Provider))
	if strings.TrimSpace(t.BaseURL) != "" {
		if loopbackURL(t.BaseURL, true) {
			return Decision{Allowed: true}
		}
		return deny("Private Mode is on: endpoint %s is not a local address, so prompts would leave this machine.", safeURL(t.BaseURL))
	}
	if localProviders[provider] {
		if t.BaseURLResolved {
			return deny("Private Mode is on: local provider %q has no confirmed local endpoint.", clean(provider))
		}
		return Decision{Allowed: true, Warning: "The endpoint for this local provider could not be verified as local."}
	}
	switch {
	case provider != "":
		return deny("Private Mode is on: provider %q is a remote service. Choose a local provider (Ollama, LM Studio or MLX).", clean(provider))
	case strings.TrimSpace(t.Agent) != "":
		return deny("Private Mode is on: agent %q uses a remote model by default. Choose a local provider (Ollama, LM Studio or MLX).", clean(strings.TrimSpace(t.Agent)))
	default:
		return deny("Private Mode is on: no local provider was specified. Choose Ollama, LM Studio or MLX.")
	}
}

// evalMCP runs after the caller has handled in-process servers, so every
// transport reaching it is judged on its URL (explicit scheme required) or
// stdio. Anything else, including in_process, is denied.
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
	case "http", "https", "sse", "streamable_http", "streamable-http", "streamable":
		if loopbackURL(t.URL, false) {
			return Decision{Allowed: true}
		}
		return deny("Private Mode is on: MCP server %q at %s is remote.", clean(t.Name), safeURL(t.URL))
	default:
		return deny("Private Mode is on: MCP server %q uses an unsupported transport %q.", clean(t.Name), clean(t.Transport))
	}
}

func deny(format string, args ...any) Decision {
	return Decision{Allowed: false, Reason: clean(fmt.Sprintf(format, args...))}
}

func launchSummary(t LaunchTarget) string {
	parts := []string{"agent=" + clean(t.Agent), "provider=" + clean(t.Provider), "model=" + clean(t.Model)}
	if t.BaseURL != "" {
		parts = append(parts, "baseUrl="+safeURL(t.BaseURL))
	}
	return strings.Join(parts, " ")
}

var envAssign = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*=`)

func mcpSummary(t MCPTarget) string {
	parts := []string{"name=" + clean(t.Name), "transport=" + clean(t.Transport)}
	if t.URL != "" {
		parts = append(parts, "url="+safeURL(t.URL))
	}
	if t.Command != "" {
		// Base name of the executable only: args, env assignments and paths may embed secrets.
		fields := strings.Fields(t.Command)
		for len(fields) > 0 && envAssign.MatchString(fields[0]) {
			fields = fields[1:]
		}
		cmd := "(command)"
		if len(fields) > 0 && !strings.Contains(fields[0], "=") {
			cmd = clean(filepath.Base(fields[0]))
		}
		parts = append(parts, "command="+cmd)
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
	if err := os.Rename(tmp.Name(), path); err != nil {
		return err
	}
	// Persist the rename itself so a crash cannot resurrect the old policy.
	d, err := os.Open(filepath.Dir(path))
	if err != nil {
		return err
	}
	defer d.Close()
	return d.Sync()
}
