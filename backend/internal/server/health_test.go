package server

import (
	"encoding/json"
	"net/http/httptest"
	"testing"
)

func TestHealthIdentifiesTheProcessAndReportsDraining(t *testing.T) {
	s := &Server{InstanceID: "launch-1", Version: "v1.2.3"}
	health := func() (h healthResponse) {
		t.Helper()
		w := httptest.NewRecorder()
		s.Handler().ServeHTTP(w, httptest.NewRequest("GET", "/health", nil))
		if err := json.Unmarshal(w.Body.Bytes(), &h); err != nil {
			t.Fatal(err)
		}
		return h
	}
	if h := health(); !h.OK || h.InstanceID != "launch-1" || h.Version != "v1.2.3" || h.Draining {
		t.Fatalf("health = %+v", h)
	}
	s.BeginDrain()
	if h := health(); !h.OK || !h.Draining {
		t.Fatalf("draining health = %+v", h)
	}
}
