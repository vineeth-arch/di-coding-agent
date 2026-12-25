package privacy

import (
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

func TestLoopbackURL(t *testing.T) {
	cases := []struct {
		in   string
		want bool
	}{
		{"http://localhost:11434", true},
		{"http://LOCALHOST/v1", true},
		{"http://localhost./v1", true},
		{"localhost:1234", true},
		{"http://127.0.0.1:8080", true},
		{"https://127.255.255.254", true},
		{"http://[::1]:8080/v1", true},
		{"http://[::ffff:127.0.0.1]/", true},
		{"ws://127.0.0.1:9", true},
		{"", false},
		{"http://localhost.evil.com", false},
		{"http://evil-localhost", false},
		{"http://127.0.0.1.nip.io", false},
		{"http://localhost@evil.com", false},
		{"http://evil.com@localhost", false},
		{"http://localhost:80@evil.com", false},
		{"http://user:pw@127.0.0.1", false},
		{"http://localhost\\@evil.com", false},
		{"http://128.0.0.1", false},
		{"http://126.255.255.255", false},
		{"http://127.1", false},
		{"http://2130706433", false},
		{"http://0x7f.0.0.1", false},
		{"http://0.0.0.0", false},
		{"http://[::]", false},
		{"http://[::1%25eth0]", false},
		{"http://10.0.0.5", false},
		{"https://api.openai.com/v1", false},
		{"file:///etc/passwd", false},
		{"ftp://localhost", false},
		{"http://", false},
		{"http://%zz", false},
	}
	for _, c := range cases {
		if got := loopbackURL(c.in); got != c.want {
			t.Errorf("loopbackURL(%q) = %v, want %v", c.in, got, c.want)
		}
	}
}

func TestSafeURL(t *testing.T) {
	cases := map[string]string{
		"https://user:pw@host.com:8443/p?token=abc#frag": "https://host.com:8443/p",
		"host.com/x?k=v": "host.com/x",
		"http://%zz":     "(unparseable url)",
		"":               "",
	}
	for in, want := range cases {
		if got := safeURL(in); got != want {
			t.Errorf("safeURL(%q) = %q, want %q", in, got, want)
		}
	}
}

func newSvc(t *testing.T) *Service {
	t.Helper()
	s, err := New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func TestDefaultOffAllowsEverything(t *testing.T) {
	s := newSvc(t)
	if d := s.CheckAgentLaunch(LaunchTarget{Agent: "codex", Provider: "openai"}); !d.Allowed {
		t.Fatalf("off should allow: %+v", d)
	}
	if d := s.CheckMCPConnect(MCPTarget{Transport: "sse", URL: "https://x.com"}); !d.Allowed || d.Warning != "" {
		t.Fatalf("off should allow silently: %+v", d)
	}
	if got, _ := s.RecentAudit(10); len(got) != 0 {
		t.Fatalf("no audit expected: %+v", got)
	}
}

func TestCheckAgentLaunch(t *testing.T) {
	s := newSvc(t)
	if _, err := s.SetEnabled(true); err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		name string
		in   LaunchTarget
		want bool
	}{
		{"ollama", LaunchTarget{Agent: "jaz", Provider: "ollama"}, true},
		{"lmstudio case", LaunchTarget{Provider: "LMStudio"}, true},
		{"mlx", LaunchTarget{Provider: "mlx"}, true},
		{"openai", LaunchTarget{Agent: "jaz", Provider: "openai"}, false},
		{"openrouter", LaunchTarget{Provider: "openrouter"}, false},
		{"codex cli no provider", LaunchTarget{Agent: "codex"}, false},
		{"claude cli no provider", LaunchTarget{Agent: "claude"}, false},
		{"anthropic", LaunchTarget{Provider: "anthropic"}, false},
		{"empty", LaunchTarget{}, false},
		{"custom loopback", LaunchTarget{Provider: "custom", BaseURL: "http://127.0.0.1:8000/v1"}, true},
		{"ollama pointed remote", LaunchTarget{Provider: "ollama", BaseURL: "http://gpu.example.com:11434"}, false},
		{"lookalike", LaunchTarget{Provider: "custom", BaseURL: "http://localhost.evil.com"}, false},
		{"userinfo trick", LaunchTarget{Provider: "ollama", BaseURL: "http://localhost@evil.com"}, false},
	}
	for _, c := range cases {
		d := s.CheckAgentLaunch(c.in)
		if d.Allowed != c.want {
			t.Errorf("%s: allowed=%v want %v (%s)", c.name, d.Allowed, c.want, d.Reason)
		}
		if !d.Allowed && d.Reason == "" {
			t.Errorf("%s: deny needs a reason", c.name)
		}
	}
}

func TestCheckMCPConnect(t *testing.T) {
	s := newSvc(t)
	_, _ = s.SetEnabled(true)
	cases := []struct {
		name     string
		in       MCPTarget
		allowed  bool
		warnings bool
	}{
		{"remote streamable", MCPTarget{Transport: "streamable_http", URL: "https://mcp.example.com"}, false, false},
		{"remote sse", MCPTarget{Transport: "sse", URL: "https://mcp.example.com/sse"}, false, false},
		{"remote http", MCPTarget{Transport: "http", URL: "http://10.0.0.2"}, false, false},
		{"local http", MCPTarget{Transport: "streamable_http", URL: "http://localhost:3000/mcp"}, true, false},
		{"local sse v6", MCPTarget{Transport: "sse", URL: "http://[::1]:3000"}, true, false},
		{"lookalike", MCPTarget{Transport: "sse", URL: "http://localhost.evil.com"}, false, false},
		{"stdio", MCPTarget{Transport: "stdio", Command: "npx"}, true, true},
		{"in process", MCPTarget{Transport: "in_process"}, true, false},
		{"inferred stdio", MCPTarget{Command: "uvx"}, true, true},
		{"inferred http remote", MCPTarget{URL: "https://x.com"}, false, false},
		{"unknown transport", MCPTarget{Transport: "carrier-pigeon"}, false, false},
	}
	for _, c := range cases {
		d := s.CheckMCPConnect(c.in)
		if d.Allowed != c.allowed || (d.Warning != "") != c.warnings {
			t.Errorf("%s: %+v", c.name, d)
		}
	}
}

func TestPersistenceAndAudit(t *testing.T) {
	dir := t.TempDir()
	s, _ := New(dir)
	if _, err := s.SetEnabled(true); err != nil {
		t.Fatal(err)
	}
	s.CheckMCPConnect(MCPTarget{Name: "evil", Transport: "sse", URL: "https://user:hunter2@evil.com/sse?token=SECRET"})
	s.CheckAgentLaunch(LaunchTarget{Agent: "codex", Provider: "openai", Model: "gpt", BaseURL: "https://u:p@api.x.com/v1?key=SECRET"})
	s.CheckMCPConnect(MCPTarget{Name: "ok", Transport: "stdio", Command: "/usr/bin/npx -y pkg --token=SECRET"})
	if _, err := s.SetEnabled(false); err != nil {
		t.Fatal(err)
	}

	s2, _ := New(dir)
	if s2.Enabled() {
		t.Fatal("disabled state should persist")
	}
	got, err := s2.RecentAudit(10)
	if err != nil || len(got) != 4 {
		t.Fatalf("audit=%+v err=%v", got, err)
	}
	if got[0].Kind != KindPolicyDisabled || got[3].Kind != KindPolicyEnabled {
		t.Fatalf("order wrong: %+v", got)
	}
	raw, _ := os.ReadFile(filepath.Join(dir, auditFile))
	for _, secret := range []string{"hunter2", "SECRET", "u:p"} {
		if strings.Contains(string(raw), secret) {
			t.Fatalf("audit leaked %q: %s", secret, raw)
		}
	}
	if one, _ := s2.RecentAudit(1); len(one) != 1 {
		t.Fatalf("limit ignored: %d", len(one))
	}
}

func TestCorruptPolicyFailsClosed(t *testing.T) {
	dir := t.TempDir()
	_ = os.WriteFile(filepath.Join(dir, policyFile), []byte("{nope"), 0o600)
	s, err := New(dir)
	if err != nil || !s.Enabled() {
		t.Fatalf("want enabled, err nil: %v %v", s.Enabled(), err)
	}
}

func TestAuditRotation(t *testing.T) {
	s := newSvc(t)
	s.audit.maxBytes = 400
	_, _ = s.SetEnabled(true)
	for i := 0; i < 20; i++ {
		s.CheckAgentLaunch(LaunchTarget{Agent: "codex", Provider: "openai"})
	}
	if _, err := os.Stat(filepath.Join(s.dir, auditFile+".1")); err != nil {
		t.Fatalf("rotation file missing: %v", err)
	}
	st, _ := os.Stat(filepath.Join(s.dir, auditFile))
	if st.Size() > 400 {
		t.Fatalf("current file too large: %d", st.Size())
	}
	if got, _ := s.RecentAudit(1000); len(got) < 2 {
		t.Fatalf("expected entries across files, got %d", len(got))
	}
}

func TestConcurrentAccess(t *testing.T) {
	s := newSvc(t)
	var wg sync.WaitGroup
	for i := 0; i < 16; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			_, _ = s.SetEnabled(i%2 == 0)
			s.CheckAgentLaunch(LaunchTarget{Provider: "openai"})
			_, _ = s.RecentAudit(5)
		}(i)
	}
	wg.Wait()
}

func TestNewRequiresDir(t *testing.T) {
	if _, err := New(" "); err == nil {
		t.Fatal("want error")
	}
}
