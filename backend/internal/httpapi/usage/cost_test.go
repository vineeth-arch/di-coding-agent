package usage

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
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

func TestCostHandlerBadInput(t *testing.T) {
	h := NewCostHandler(costService(t))
	for _, url := range []string{"/v1/usage/cost?range=90d", "/v1/usage/cost?timezone=Nope/Zone"} {
		res := httptest.NewRecorder()
		h.ServeHTTP(res, httptest.NewRequest(http.MethodGet, url, nil))
		if res.Code != http.StatusBadRequest {
			t.Errorf("%s: status %d", url, res.Code)
		}
	}
	res := httptest.NewRecorder()
	h.ServeHTTP(res, httptest.NewRequest(http.MethodPost, "/v1/usage/cost", nil))
	if res.Code != http.StatusMethodNotAllowed {
		t.Errorf("post status %d", res.Code)
	}
}

func TestLimitsHandlerAndAlerts(t *testing.T) {
	t.Setenv("DI_USD_INR", "100")
	limits := usagecore.NewLimitStore(usagecore.LimitsPath(t.TempDir()))
	lh := NewLimitsHandler(limits)

	res := httptest.NewRecorder()
	lh.ServeHTTP(res, httptest.NewRequest(http.MethodGet, "/v1/usage/limits", nil))
	if res.Code != 200 || !strings.Contains(res.Body.String(), `"daily_inr":0`) {
		t.Fatalf("empty get: %d %s", res.Code, res.Body)
	}

	put := func(body string) int {
		r := httptest.NewRecorder()
		lh.ServeHTTP(r, httptest.NewRequest(http.MethodPut, "/v1/usage/limits", strings.NewReader(body)))
		return r.Code
	}
	if c := put(`{"daily_inr":-1,"monthly_inr":5}`); c != http.StatusBadRequest {
		t.Fatalf("negative: %d", c)
	}
	if c := put(`{"daily_inr":1,"bogus":5}`); c != http.StatusBadRequest {
		t.Fatalf("unknown field: %d", c)
	}
	if c := put(`not json`); c != http.StatusBadRequest {
		t.Fatalf("bad json: %d", c)
	}
	if c := put(`{"daily_inr":1,"monthly_inr":100000}`); c != 200 {
		t.Fatalf("valid put: %d", c)
	}

	ah := NewAlertsHandler(costService(t), limits)
	res = httptest.NewRecorder()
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
	if got.Daily.State != "exceeded" || got.Monthly.State != "ok" {
		t.Fatalf("alerts %+v", got)
	}
}
