package redact

import (
	"strings"
	"testing"
)

func TestText(t *testing.T) {
	secrets := []string{"sk-ant-abcdefghijklmnop", "ghp_abcdefghijklmnop1234", "Bearer eyJhbGciOiJIUzI1NiJ9.abc", `"access_token": "zzzzzzzz"`, "password=hunter22secret", "AIzaSyA1234567890abcdefgh"}
	for _, in := range secrets {
		out := Text("before " + in + " after")
		if !strings.Contains(out, "[REDACTED]") || strings.Contains(out, "hunter22") || strings.Contains(out, "abcdefghijklmnop") || strings.Contains(out, "zzzzzzzz") {
			t.Errorf("not redacted: %q -> %q", in, out)
		}
		if !strings.HasPrefix(out, "before ") || !strings.HasSuffix(out, " after") {
			t.Errorf("surrounding text damaged: %q", out)
		}
	}
	if got := Text("go test ./... passed"); got != "go test ./... passed" {
		t.Errorf("plain text changed: %q", got)
	}
}
