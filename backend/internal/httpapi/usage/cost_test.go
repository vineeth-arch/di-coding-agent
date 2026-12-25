package usage

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gluonfield/jaz/backend/internal/storage"
	jsonstore "github.com/gluonfield/jaz/backend/internal/storage/json"
	usagecore "github.com/gluonfield/jaz/backend/internal/usage"
)

func costService(t *testing.T) usagecore.Service {
	t.Helper()
	store, err := jsonstore.New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	for _, model := range []string{"gpt-5.4", "mystery-model"} {
		session, err := store.CreateSession(storage.CreateSession{Slug: model, Runtime: storage.RuntimeACP,
			RuntimeRef: &storage.RuntimeRef{Agent: "codex"}, ModelProvider: "openai", Model: model})
		if err != nil {
			t.Fatal(err)
		}
		if err := store.AddUsage(session.ID, storage.Usage{InputTokens: 1_000_000, OutputTokens: 100_000}); err != nil {
			t.Fatal(err)
		}
	}
	return usagecore.NewService(store)
}

func TestCostHandler(t *testing.T) {
	t.Setenv("DI_USD_INR", "100")
	h := NewCostHandler(costService(t))
	res := httptest.NewRecorder()
	h.ServeHTTP(res, httptest.NewRequest(http.MethodGet, "/v1/usage/cost?range=7d&timezone=UTC", nil))
	if res.Code != http.StatusOK {
		t.Fatalf("status %d %s", res.Code, res.Body)
	}
	var got struct {
		Range string `json:"range"`
		Total struct {
			INR   float64 `json:"inr"`
			Label string  `json:"label"`
		} `json:"total"`
		Complete      bool     `json:"complete"`
		UnknownModels []string `json:"unknown_models"`
		Rate          struct {
			USDINR float64 `json:"usd_inr"`
		} `json:"rate"`
		Models []struct {
			Model string `json:"model"`
			Cost  struct {
				INR   *float64 `json:"inr"`
				Label string   `json:"label"`
				Known bool     `json:"known"`
			} `json:"cost"`
		} `json:"models"`
	}
	if err := json.Unmarshal(res.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if got.Range != "7d" || got.Total.Label != "estimate" || got.Total.INR <= 0 || got.Complete ||
		len(got.UnknownModels) != 1 || got.Rate.USDINR != 100 || len(got.Models) != 2 {
		t.Fatalf("got %+v", got)
	}
	for _, m := range got.Models {
		if m.Model == "mystery-model" && (m.Cost.Known || m.Cost.INR != nil) {
			t.Fatalf("unknown model must not report a figure: %+v", m)
		}
	}
}

func TestCostHandlerNothingPricedIsNull(t *testing.T) {
	store, _ := jsonstore.New(t.TempDir())
	session, _ := store.CreateSession(storage.CreateSession{Slug: "m", Runtime: storage.RuntimeACP,
		RuntimeRef: &storage.RuntimeRef{Agent: "codex"}, ModelProvider: "openai", Model: "mystery-model"})
	_ = store.AddUsage(session.ID, storage.Usage{InputTokens: 10})
	res := httptest.NewRecorder()
	NewCostHandler(usagecore.NewService(store)).ServeHTTP(res, httptest.NewRequest(http.MethodGet, "/v1/usage/cost", nil))
	var got struct {
		Total struct {
			USD, INR      *float64
			Known         bool
			Partial       bool     `json:"partial"`
			UnknownModels []string `json:"unknown_models"`
		} `json:"total"`
		Notes []string `json:"notes"`
	}
	if err := json.Unmarshal(res.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if got.Total.INR != nil || got.Total.USD != nil || got.Total.Known || !got.Total.Partial || len(got.Total.UnknownModels) != 1 {
		t.Fatalf("total = %+v", got.Total)
	}
	if len(got.Notes) == 0 || !strings.Contains(got.Notes[0], "cache writes assumed 1.25×") {
		t.Fatalf("notes = %v", got.Notes)
	}
}

func TestCostHandlerBadInput(t *testing.T) {
	h := NewCostHandler(costService(t))
	for _, url := range []string{"/v1/usage/cost?range=90d", "/v1/usage/cost?timezone=Nope/Zone"} {
		res := httptest.NewRecorder()
		h.ServeHTTP(res, httptest.NewRequest(http.MethodGet, url, nil))
		if res.Code != http.StatusBadRequest {
			t.Errorf("%s: status %d", url, res.Code)
		}
	}
}

func putLimits(h http.Handler, body string) *httptest.ResponseRecorder {
	r := httptest.NewRecorder()
	h.ServeHTTP(r, httptest.NewRequest(http.MethodPut, "/v1/usage/limits", strings.NewReader(body)))
	return r
}

func TestLimitsHandlers(t *testing.T) {
	dir := t.TempDir()
	limits := usagecore.NewLimitStore(usagecore.LimitsPath(dir))
	get, put := NewLimitsGetHandler(limits), NewLimitsPutHandler(limits)

	res := httptest.NewRecorder()
	get.ServeHTTP(res, httptest.NewRequest(http.MethodGet, "/v1/usage/limits", nil))
	if res.Code != 200 || !strings.Contains(res.Body.String(), `"daily_inr":0`) {
		t.Fatalf("empty get: %d %s", res.Code, res.Body)
	}
	for _, c := range []struct {
		body string
		want int
	}{
		{`{"daily_inr":-1,"monthly_inr":5}`, 400},
		{`{"daily_inr":1,"bogus":5}`, 400},
		{`not json`, 400},
		{`{}`, 400},
		{`{"daily_inr":1} {"x":1}`, 400},
		{`{"daily_inr":1}garbage`, 400},
		{`{"daily_inr":1,"monthly_inr":100000}`, 200},
		{`{"daily_inr":2}`, 200}, // merges: monthly stays
		{`{"daily_inr":1,"pad":"` + strings.Repeat("a", 5000) + `"}`, 413},
	} {
		body, want := c.body, c.want
		if got := putLimits(put, body).Code; got != want {
			t.Errorf("%.40s: status %d want %d", body, got, want)
		}
	}
	res = httptest.NewRecorder()
	get.ServeHTTP(res, httptest.NewRequest(http.MethodGet, "/v1/usage/limits", nil))
	if !strings.Contains(res.Body.String(), `"daily_inr":2`) || !strings.Contains(res.Body.String(), `"monthly_inr":100000`) {
		t.Fatalf("merge failed: %s", res.Body)
	}
}

func TestAlertsHandlerAndCorruptLimits(t *testing.T) {
	t.Setenv("DI_USD_INR", "100")
	dir := t.TempDir()
	limits := usagecore.NewLimitStore(usagecore.LimitsPath(dir))
	if c := putLimits(NewLimitsPutHandler(limits), `{"daily_inr":1,"monthly_inr":100000}`).Code; c != 200 {
		t.Fatalf("put %d", c)
	}
	ah := NewAlertsHandler(costService(t), limits)
	res := httptest.NewRecorder()
	ah.ServeHTTP(res, httptest.NewRequest(http.MethodGet, "/v1/usage/alerts?timezone=UTC", nil))
	if res.Code != 200 {
		t.Fatalf("alerts %d %s", res.Code, res.Body)
	}
	var got struct {
		Daily   struct{ State string } `json:"daily"`
		Monthly struct{ State string } `json:"monthly"`
	}
	if err := json.Unmarshal(res.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if got.Daily.State != "exceeded" || got.Monthly.State != "unknown" {
		t.Fatalf("alerts %+v (mystery-model is unpriced so monthly is unknown)", got)
	}

	// Corrupt file: 200, no limits, warning, no path leaked.
	if err := os.WriteFile(usagecore.LimitsPath(dir), []byte("{bad"), 0o600); err != nil {
		t.Fatal(err)
	}
	res = httptest.NewRecorder()
	ah.ServeHTTP(res, httptest.NewRequest(http.MethodGet, "/v1/usage/alerts?timezone=UTC", nil))
	body := res.Body.String()
	if res.Code != 200 || !strings.Contains(body, `"warnings"`) || !strings.Contains(body, `"state":"none"`) || strings.Contains(body, dir) {
		t.Fatalf("corrupt: %d %s", res.Code, body)
	}
}

func TestInternalErrorHidesPath(t *testing.T) {
	// A path whose parent is a file makes Load fail with an I/O error.
	dir := t.TempDir()
	file := filepath.Join(dir, "f")
	_ = os.WriteFile(file, nil, 0o600)
	h := NewLimitsGetHandler(usagecore.NewLimitStore(filepath.Join(file, "spend_limits.json")))
	res := httptest.NewRecorder()
	h.ServeHTTP(res, httptest.NewRequest(http.MethodGet, "/", nil))
	if res.Code != 500 || strings.Contains(res.Body.String(), dir) || !strings.Contains(res.Body.String(), "internal error") {
		t.Fatalf("%d %s", res.Code, res.Body)
	}
}
