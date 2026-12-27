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

func TestTextHidesKeysInADiff(t *testing.T) {
	const kind = "PRIVATE KEY"
	for name, in := range map[string]string{
		"whole key":    "+-----BEGIN RSA " + kind + "-----\n+MIIsecretbody\n+-----END RSA " + kind + "-----",
		"cut key":      "+-----BEGIN OPENSSH " + kind + "-----\n+MIIsecretbody",
		"AWS key id":   "+aws = AKIA" + "ABCDEFGHIJKLMNOP",
		"signed token": "+x eyJhbGciOiJIUzI1NiJ9.eyJzdWIiOiJzZWNyZXRib2R5In0.c2VjcmV0Ym9keXNpZw",
	} {
		out := Text("before\n" + in)
		if !strings.HasPrefix(out, "before\n") || !strings.Contains(out, "[REDACTED") {
			t.Errorf("%s: not redacted: %q", name, out)
		}
		for _, leak := range []string{"MIIsecretbody", "ABCDEFGHIJKLMNOP", "c2VjcmV0"} {
			if strings.Contains(out, leak) {
				t.Errorf("%s leaked: %q", name, out)
			}
		}
	}
	const plain = "+commit 3f2a9c1d4e5b6a7f8091a2b3c4d5e6f708192a3b, id 6f616b42-0ed8-571e-823f-ee4aca6b7ce9"
	if got := Text(plain); got != plain {
		t.Errorf("hashes changed: %q", got)
	}
}
