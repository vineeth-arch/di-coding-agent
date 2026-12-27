package mistral

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
)

func TestSpendGateSendsNothingWhileRefused(t *testing.T) {
	var requests atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { requests.Add(1) }))
	defer server.Close()
	client := New(Config{APIKey: "fake", BaseURL: server.URL})
	client.SetSpendGate(func(baseURL string) error {
		if baseURL != server.URL {
			t.Errorf("gate saw %q", baseURL)
		}
		return errors.New("paid API is off")
	})

	if _, err := client.Transcribe(context.Background(), strings.NewReader("audio"), "a.wav"); err == nil {
		t.Error("transcribe ran")
	}
	if _, err := client.Speak(context.Background(), "hello"); err == nil {
		t.Error("speech ran")
	}
	if n := requests.Load(); n != 0 {
		t.Fatalf("%d requests reached the paid endpoint", n)
	}
}
