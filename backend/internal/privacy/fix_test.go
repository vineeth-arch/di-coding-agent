package privacy

import (
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLoopbackStrictCases(t *testing.T) {
	cases := []struct {
		in      string
		strict  bool // MCP: scheme required
		lenient bool // provider BaseURL
	}{
		{"http://localhost./x", true, true},
		{"http://127.0.0.1./x", false, false},
		{"http://[::1]./x", false, false},
		{"http://::1./x", false, false},
		{"localhost:11434", false, true},
		{"127.0.0.1:8080", false, true},
		{"http://localhost:11434", true, true},
	}
	for _, c := range cases {
		if got := loopbackURL(c.in, false); got != c.strict {
			t.Errorf("strict %q = %v want %v", c.in, got, c.strict)
		}
		if got := loopbackURL(c.in, true); got != c.lenient {
			t.Errorf("lenient %q = %v want %v", c.in, got, c.lenient)
		}
	}
}

func TestSafeURLHostOnly(t *testing.T) {
	cases := map[string]string{
		"https://u:p@host.com:8443/secret/path?token=abc#f": "https://host.com:8443",
		"host.com/x?k=v": "host.com",
		"http://%zz":     "(unparseable url)",
	}
	for in, want := range cases {
		if got := safeURL(in); got != want {
			t.Errorf("safeURL(%q)=%q want %q", in, got, want)
		}
	}
}

func TestMCPSummary(t *testing.T) {
	cases := map[string]string{
		"/usr/bin/npx -y pkg":       "command=npx",
		"API_KEY=SECRET npx -y pkg": "command=npx",
		"A=1 B=2 /opt/x/uvx":        "command=uvx",
		"A=1":                       "command=(command)",
		"/path/a=b run":             "command=(command)",
		"":                          "",
	}
	for in, want := range cases {
		got := mcpSummary(MCPTarget{Name: "n", Transport: "stdio", Command: in})
		if want == "" {
			if strings.Contains(got, "command=") {
				t.Errorf("%q: %s", in, got)
			}
			continue
		}
		if !strings.Contains(got, want) || strings.Contains(got, "SECRET") {
			t.Errorf("%q: %s", in, got)
		}
	}
}

func TestCleanCapsAndStrips(t *testing.T) {
	got := clean("a\nb\x00c\x1b[31m" + strings.Repeat("é", 500))
	if strings.ContainsAny(got, "\n\x00\x1b") || len([]rune(got)) > 128 {
		t.Fatalf("bad: %q (%d)", got, len([]rune(got)))
	}
	s := newSvc(t)
	_, _ = s.SetEnabled(true)
	d := s.CheckMCPConnect(MCPTarget{Name: strings.Repeat("x", 1000) + "\nFAKE", Transport: "sse", URL: "https://e.com"})
	if len([]rune(d.Reason)) > 128 || strings.Contains(d.Reason, "\n") {
		t.Fatalf("reason: %q", d.Reason)
	}
	e, _ := s.RecentAudit(1)
	if len([]rune(e[0].Target)) > 128*4 || strings.Contains(e[0].Target, "\n") {
		t.Fatalf("target: %q", e[0].Target)
	}
}

func TestMCPFixes(t *testing.T) {
	s := newSvc(t)
	_, _ = s.SetEnabled(true)
	for _, tr := range []MCPTarget{
		{Transport: "in_process"},
		{Transport: "sse", URL: "localhost:3000"},
		{Transport: "streamable_http", URL: "127.0.0.1:3000/mcp"},
	} {
		if d := s.PreviewMCPConnect(tr); d.Allowed {
			t.Errorf("should deny %+v", tr)
		}
	}
}

func TestLaunchBaseURLResolved(t *testing.T) {
	s := newSvc(t)
	_, _ = s.SetEnabled(true)
	d := s.PreviewAgentLaunch(LaunchTarget{Provider: "ollama"})
	if !d.Allowed || d.Warning == "" {
		t.Fatalf("unknown base url: %+v", d)
	}
	if d := s.PreviewAgentLaunch(LaunchTarget{Provider: "ollama", BaseURLResolved: true}); d.Allowed {
		t.Fatalf("resolved but empty must deny: %+v", d)
	}
	if d := s.PreviewAgentLaunch(LaunchTarget{Provider: "openai", BaseURL: "http://localhost:4000", BaseURLResolved: true}); !d.Allowed {
		t.Fatalf("local proxy: %+v", d)
	}
	if d := s.PreviewAgentLaunch(LaunchTarget{Provider: "openai"}); d.Allowed {
		t.Fatalf("remote: %+v", d)
	}
}

func TestFailClosedLoads(t *testing.T) {
	for name, content := range map[string]string{"empty obj": `{}`, "null": `null`, "garbage": `{x`, "wrong type": `{"enabled":"yes"}`} {
		dir := t.TempDir()
		_ = os.WriteFile(filepath.Join(dir, policyFile), []byte(content), 0o600)
		s, err := New(dir)
		if err != nil || !s.Enabled() {
			t.Fatalf("%s: enabled=%v err=%v", name, s.Enabled(), err)
		}
		// A PUT after a corrupt load is always audited, even when the value matches.
		if _, err := s.SetEnabled(true); err != nil {
			t.Fatal(err)
		}
		if got, _ := s.RecentAudit(5); len(got) != 1 || got[0].Kind != KindPolicyEnabled {
			t.Fatalf("%s: audit %+v", name, got)
		}
		if _, err := s.SetEnabled(true); err != nil {
			t.Fatal(err)
		}
		if got, _ := s.RecentAudit(5); len(got) != 1 {
			t.Fatalf("%s: no-op PUT after recovery must not audit: %+v", name, got)
		}
	}
	// Non-ENOENT read error: path is a directory.
	dir := t.TempDir()
	_ = os.Mkdir(filepath.Join(dir, policyFile), 0o700)
	s, err := New(dir)
	if err == nil || s == nil || !s.Enabled() {
		t.Fatalf("want enabled service plus error, got %v %v", s, err)
	}
}

func TestNilService(t *testing.T) {
	var s *Service
	if !s.Enabled() || !s.Policy().Enabled {
		t.Fatal("nil must be enabled")
	}
	if d := s.CheckAgentLaunch(LaunchTarget{Provider: "ollama", BaseURLResolved: true, BaseURL: "http://localhost"}); !d.Allowed {
		t.Fatalf("nil still evaluates loopback: %+v", d)
	}
	if d := s.CheckAgentLaunch(LaunchTarget{Provider: "openai"}); d.Allowed {
		t.Fatal("nil must deny remote")
	}
	if d := s.CheckMCPConnect(MCPTarget{Transport: "sse", URL: "https://x.com"}); d.Allowed {
		t.Fatal("nil must deny remote mcp")
	}
	if _, err := s.SetEnabled(true); err == nil {
		t.Fatal("nil SetEnabled should error")
	}
	if got, err := s.RecentAudit(5); err != nil || got != nil {
		t.Fatalf("%v %v", got, err)
	}
	req, _ := http.NewRequest("GET", "https://evil.com", nil)
	if s.CheckRedirect(req, nil) == nil {
		t.Fatal("nil redirect must deny")
	}
}

func TestCheckRedirect(t *testing.T) {
	s := newSvc(t)
	mk := func(u string) *http.Request { r := &http.Request{URL: mustURL(t, u)}; return r }
	if err := s.CheckRedirect(mk("https://evil.com/x"), nil); err != nil {
		t.Fatalf("off: %v", err)
	}
	_, _ = s.SetEnabled(true)
	via := []*http.Request{mk("http://localhost:3000/a?token=SECRET")}
	if err := s.CheckRedirect(mk("http://127.0.0.1:3000/b"), via); err != nil {
		t.Fatalf("loopback: %v", err)
	}
	if err := s.CheckRedirect(mk("https://u:p@evil.com/b?k=SECRET"), via); err == nil {
		t.Fatal("remote redirect must deny")
	}
	got, _ := s.RecentAudit(1)
	if len(got) != 1 || got[0].Kind != KindRedirectDenied || strings.Contains(got[0].Target, "SECRET") || strings.Contains(got[0].Target, "u:p") {
		t.Fatalf("audit: %+v", got)
	}
	many := make([]*http.Request, 10)
	if err := s.CheckRedirect(mk("http://localhost/"), many); err == nil {
		t.Fatal("too many redirects")
	}
}

func mustURL(t *testing.T, s string) *url.URL {
	t.Helper()
	u, err := url.Parse(s)
	if err != nil {
		t.Fatal(err)
	}
	return u
}

func TestAuditReadTolerance(t *testing.T) {
	s := newSvc(t)
	p := filepath.Join(s.dir, auditFile)
	big := strings.Repeat("z", 200<<10)
	body := "not json\n" + `{"time":"2026-01-01T00:00:00Z","kind":"agent_launch_denied","target":"a","reason":"r"}` + "\n" + big + "\n" +
		`{"time":"2026-01-02T00:00:00Z","kind":"mcp_connect_denied","target":"b","reason":"r"}` + "\n"
	_ = os.WriteFile(p, []byte(body), 0o600)
	got, err := s.RecentAudit(10)
	if err != nil || len(got) != 2 || got[0].Target != "b" {
		t.Fatalf("%+v %v", got, err)
	}
}

func TestAuditReadsOnlyTail(t *testing.T) {
	s := newSvc(t)
	p := filepath.Join(s.dir, auditFile)
	old := `{"time":"2026-01-01T00:00:00Z","kind":"x","target":"old","reason":"r"}` + "\n"
	pad := strings.Repeat(`{"time":"2026-01-02T00:00:00Z","kind":"x","target":"pad","reason":"r"}`+"\n", 20000)
	_ = os.WriteFile(p, []byte(old+pad), 0o600)
	got, err := s.RecentAudit(1000)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range got {
		if e.Target == "old" {
			t.Fatal("head of a >1MB file should not be read")
		}
	}
	if len(got) == 0 {
		t.Fatal("tail empty")
	}
}

func TestRotationFallbackTruncates(t *testing.T) {
	s := newSvc(t)
	s.audit.maxBytes = 300
	// A directory at .1 makes the rename fail; the log must still stay bounded.
	_ = os.MkdirAll(filepath.Join(s.dir, auditFile+".1", "keep"), 0o700)
	_, _ = s.SetEnabled(true)
	for i := 0; i < 20; i++ {
		s.CheckAgentLaunch(LaunchTarget{Provider: "openai"})
	}
	st, _ := os.Stat(filepath.Join(s.dir, auditFile))
	if st.Size() > 300 {
		t.Fatalf("size %d", st.Size())
	}
}
