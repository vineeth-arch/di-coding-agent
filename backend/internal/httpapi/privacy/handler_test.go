package privacy

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gluonfield/jaz/backend/internal/privacy"
)

func do(t *testing.T, fn http.HandlerFunc, method, target, body string) (int, map[string]any) {
	t.Helper()
	req := httptest.NewRequest(method, target, strings.NewReader(body))
	rec := httptest.NewRecorder()
	fn(rec, req)
	var out map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	return rec.Code, out
}

func TestHandlers(t *testing.T) {
	svc, err := privacy.New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	h := Handler{Service: svc}

	code, out := do(t, h.GetPolicy, "GET", "/", "")
	if code != 200 || out["enabled"] != false || out["limitation"] != privacy.LimitationText {
		t.Fatalf("get: %d %v", code, out)
	}
	if code, _ = do(t, h.SetPolicy, "PUT", "/", `{}`); code != 400 {
		t.Fatalf("missing enabled: %d", code)
	}
	if code, out = do(t, h.SetPolicy, "PUT", "/", `{"enabled":true}`); code != 200 || out["enabled"] != true {
		t.Fatalf("put: %d %v", code, out)
	}

	code, out = do(t, h.Check, "POST", "/", `{"kind":"agent","agent":{"agent":"jaz","provider":"openai"}}`)
	if code != 200 || out["allowed"] != false || out["reason"] == "" {
		t.Fatalf("check agent: %d %v", code, out)
	}
	code, out = do(t, h.Check, "POST", "/", `{"kind":"mcp","mcp":{"transport":"stdio","command":"npx"}}`)
	if code != 200 || out["allowed"] != true || out["warning"] == "" {
		t.Fatalf("check mcp: %d %v", code, out)
	}
	if code, _ = do(t, h.Check, "POST", "/", `{"kind":"agent"}`); code != 400 {
		t.Fatalf("bad check: %d", code)
	}

	// Previews must not be audited; only the enable entry exists.
	code, out = do(t, h.Audit, "GET", "/?limit=10", "")
	entries, _ := out["entries"].([]any)
	if code != 200 || len(entries) != 1 {
		t.Fatalf("audit: %d %v", code, out)
	}
	if code, _ = do(t, h.Audit, "GET", "/?limit=abc", ""); code != 400 {
		t.Fatalf("bad limit: %d", code)
	}
}
