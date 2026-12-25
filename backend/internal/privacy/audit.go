package privacy

import (
	"bufio"
	"encoding/json"
	"errors"
	"os"
	"sync"
	"time"
)

const (
	KindPolicyEnabled     = "policy_enabled"
	KindPolicyDisabled    = "policy_disabled"
	KindAgentLaunchDenied = "agent_launch_denied"
	KindMCPConnectDenied  = "mcp_connect_denied"

	defaultMaxAuditBytes = 5 << 20
	maxAuditList         = 1000
)

// AuditEntry is one JSON line of the audit log. Targets are pre-sanitised
// summaries: no URL userinfo or query, no env values, no headers.
type AuditEntry struct {
	Time   time.Time `json:"time"`
	Kind   string    `json:"kind"`
	Target string    `json:"target"`
	Reason string    `json:"reason"`
}

type auditLog struct {
	mu       sync.Mutex
	path     string
	maxBytes int64
}

func newAuditLog(path string, maxBytes int64) *auditLog {
	return &auditLog{path: path, maxBytes: maxBytes}
}

// append is best-effort: an audit failure must not change a policy decision.
func (a *auditLog) append(e AuditEntry) {
	line, err := json.Marshal(e)
	if err != nil {
		return
	}
	line = append(line, '\n')
	a.mu.Lock()
	defer a.mu.Unlock()
	if st, err := os.Stat(a.path); err == nil && st.Size()+int64(len(line)) > a.maxBytes {
		_ = os.Rename(a.path, a.path+".1")
	}
	f, err := os.OpenFile(a.path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		return
	}
	defer f.Close()
	_, _ = f.Write(line)
}

func (a *auditLog) recent(limit int) ([]AuditEntry, error) {
	if limit <= 0 || limit > maxAuditList {
		limit = maxAuditList
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	var all []AuditEntry
	for _, p := range []string{a.path + ".1", a.path} {
		entries, err := readEntries(p)
		if err != nil {
			return nil, err
		}
		all = append(all, entries...)
	}
	out := make([]AuditEntry, 0, min(limit, len(all)))
	for i := len(all) - 1; i >= 0 && len(out) < limit; i-- {
		out = append(out, all[i])
	}
	return out, nil
}

func readEntries(path string) ([]AuditEntry, error) {
	f, err := os.Open(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	defer f.Close()
	var out []AuditEntry
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 64*1024), 1<<20)
	for sc.Scan() {
		var e AuditEntry
		if json.Unmarshal(sc.Bytes(), &e) == nil {
			out = append(out, e)
		}
	}
	return out, sc.Err()
}
