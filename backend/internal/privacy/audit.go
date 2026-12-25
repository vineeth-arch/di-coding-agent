package privacy

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"os"
	"sync"
	"time"
)

const (
	KindPolicyEnabled     = "policy_enabled"
	KindPolicyDisabled    = "policy_disabled"
	KindAgentLaunchDenied = "agent_launch_denied"
	KindMCPConnectDenied  = "mcp_connect_denied"
	KindRedirectDenied    = "redirect_denied"

	defaultMaxAuditBytes = 5 << 20
	maxAuditList         = 1000
	auditTailBytes       = 1 << 20 // read at most this much from the end of each file
	maxAuditLine         = 64 << 10
)

// AuditEntry is one JSON line of the audit log. Targets are pre-sanitised
// summaries: no URL userinfo, path or query, no env values, no headers.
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
	e.Target, e.Reason = clean(e.Target), clean(e.Reason)
	line, err := json.Marshal(e)
	if err != nil {
		return
	}
	line = append(line, '\n')
	a.mu.Lock()
	defer a.mu.Unlock()
	if st, err := os.Stat(a.path); err == nil && st.Size()+int64(len(line)) > a.maxBytes {
		if err := os.Rename(a.path, a.path+".1"); err != nil {
			slog.Warn("privacy: audit rotation failed; resetting log", "error", err)
			if err := os.WriteFile(a.path, nil, 0o600); err != nil {
				slog.Warn("privacy: audit reset failed", "error", err)
			}
		}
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
	// Copy the raw tails under the lock; decode after releasing it.
	a.mu.Lock()
	older, err1 := readTail(a.path + ".1")
	newer, err2 := readTail(a.path)
	a.mu.Unlock()
	if err := errors.Join(err1, err2); err != nil {
		return nil, err
	}
	all := append(decodeLines(older), decodeLines(newer)...)
	out := make([]AuditEntry, 0, min(limit, len(all)))
	for i := len(all) - 1; i >= 0 && len(out) < limit; i-- {
		out = append(out, all[i])
	}
	return out, nil
}

// readTail returns roughly the last auditTailBytes of the file, starting at a
// line boundary.
func readTail(path string) ([]byte, error) {
	f, err := os.Open(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil || st.IsDir() {
		return nil, err
	}
	off := int64(0)
	if st.Size() > auditTailBytes {
		off = st.Size() - auditTailBytes
	}
	buf := make([]byte, st.Size()-off)
	if _, err := f.ReadAt(buf, off); err != nil && !errors.Is(err, io.EOF) {
		return nil, err
	}
	if off > 0 {
		if i := bytes.IndexByte(buf, '\n'); i >= 0 {
			buf = buf[i+1:]
		} else {
			buf = nil
		}
	}
	return buf, nil
}

// decodeLines skips blank, oversized and undecodable lines.
func decodeLines(b []byte) []AuditEntry {
	var out []AuditEntry
	for _, line := range bytes.Split(b, []byte{'\n'}) {
		if len(line) == 0 || len(line) > maxAuditLine {
			continue
		}
		var e AuditEntry
		if json.Unmarshal(line, &e) == nil && e.Kind != "" {
			out = append(out, e)
		}
	}
	return out
}
