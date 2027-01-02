package failover

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gluonfield/jaz/backend/internal/failover"
	sqlitestore "github.com/gluonfield/jaz/backend/internal/storage/sqlite"
)

func TestWaitEndpointsShowAndCancelAThreadsWait(t *testing.T) {
	store, err := sqlitestore.New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	service := failover.NewService(store, nil, nil, nil)
	h := Handler{Service: service}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /waits/{session}", h.GetWait)
	mux.HandleFunc("DELETE /waits/{session}", h.CancelWait)
	call := func(method string) string {
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, httptest.NewRequest(method, "/waits/t", nil))
		if w.Code != http.StatusOK {
			t.Fatalf("%s = %d %s", method, w.Code, w.Body)
		}
		return strings.TrimSpace(w.Body.String())
	}
	if got := call("GET"); got != `{}` {
		t.Fatalf("no wait = %s", got)
	}
	at := time.Date(2026, 12, 28, 14, 30, 0, 0, time.UTC)
	if err := service.SaveWait(failover.LimitWait{SessionID: "t", ResumeAt: at}); err != nil {
		t.Fatal(err)
	}
	if got := call("GET"); got != `{"resume_at":"2026-12-28T14:30:00Z"}` {
		t.Fatalf("wait = %s", got)
	}
	if err := service.SaveWait(failover.LimitWait{SessionID: "t", ResumeAt: at, Retry: 1}); err != nil {
		t.Fatal(err)
	}
	if got := call("GET"); got != `{"resume_at":"2026-12-28T14:30:00Z","reason":"network"}` {
		t.Fatalf("network wait = %s", got)
	}
	call("DELETE")
	if _, ok := service.Wait("t"); ok {
		t.Fatal("cancel kept the wait")
	}
	call("DELETE")
}

func TestSavingAPolicyWithoutTheResumeSwitchKeepsIt(t *testing.T) {
	store, err := sqlitestore.New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	h := Handler{Service: failover.NewService(store, nil, nil, nil)}
	save := func(body string) bool {
		w := httptest.NewRecorder()
		h.SavePolicy(w, httptest.NewRequest(http.MethodPut, "/policy", strings.NewReader(body)))
		if w.Code != http.StatusOK {
			t.Fatalf("save = %d %s", w.Code, w.Body)
		}
		return h.Service.Policy().ResumeAfterReset
	}
	if !save(`{"mode":"auto_safe_fallback"}`) {
		t.Fatal("a client that does not know the switch turned it off")
	}
	if save(`{"mode":"auto_safe_fallback","resume_after_reset":false}`) || save(`{"mode":"auto_safe_fallback"}`) {
		t.Fatal("the switch must stay off")
	}
}
