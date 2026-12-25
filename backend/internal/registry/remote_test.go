package registry

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"sync/atomic"
	"testing"
	"time"
)

func fixture(t *testing.T, name string) []byte {
	t.Helper()
	data, err := os.ReadFile("testdata/" + name)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

// fixtureServer serves page 1 by default and page 2 when the cursor matches.
func fixtureServer(t *testing.T, hits *atomic.Int32, lastQuery *atomic.Value) *httptest.Server {
	t.Helper()
	page1, page2 := fixture(t, "registry_servers.json"), fixture(t, "registry_servers_page2.json")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if hits != nil {
			hits.Add(1)
		}
		if lastQuery != nil {
			lastQuery.Store(r.URL.RawQuery)
		}
		if r.URL.Path != "/v0/servers" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Query().Get("cursor") == "page2-cursor" {
			_, _ = w.Write(page2)
			return
		}
		_, _ = w.Write(page1)
	}))
	t.Cleanup(srv.Close)
	return srv
}

func TestRemoteSearchMapsServers(t *testing.T) {
	var q atomic.Value
	srv := fixtureServer(t, nil, &q)
	client := NewRemoteClient(RemoteOptions{BaseURL: srv.URL})
	page, err := client.Search(context.Background(), "filesystem", "", 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(page.Servers) != 3 || page.NextCursor != "page2-cursor" {
		t.Fatalf("page = %d servers, cursor %q", len(page.Servers), page.NextCursor)
	}
	npm := page.Servers[0]
	if npm.Name != "com.pulsemcp/remote-filesystem" || npm.Version != "0.1.2" || npm.RepositoryURL != "https://github.com/pulsemcp/mcp-servers" {
		t.Fatalf("npm server = %#v", npm)
	}
	if !npm.IsLocal || npm.IsRemote || len(npm.Packages) != 1 || npm.Packages[0].RegistryType != "npm" || npm.Packages[0].Transport != "stdio" {
		t.Fatalf("npm packaging = %#v", npm)
	}
	multi := page.Servers[1]
	if len(multi.Packages) != 2 || multi.Packages[1].RegistryType != "oci" {
		t.Fatalf("multi packages = %#v", multi.Packages)
	}
	remote := page.Servers[2]
	if !remote.IsRemote || remote.IsLocal || len(remote.Remotes) != 1 || remote.Remotes[0].Transport != "sse" || remote.Remotes[0].URL == "" {
		t.Fatalf("remote = %#v", remote)
	}
	if got := remote.TransportTypes(); len(got) != 1 || got[0] != "sse" {
		t.Fatalf("transports = %v", got)
	}
	if got := q.Load().(string); got != "limit=30&search=filesystem&version=latest" {
		t.Fatalf("query = %q", got)
	}
}

func TestRemotePagination(t *testing.T) {
	srv := fixtureServer(t, nil, nil)
	client := NewRemoteClient(RemoteOptions{BaseURL: srv.URL})
	all, err := client.SearchAll(context.Background(), "filesystem", 5)
	if err != nil {
		t.Fatal(err)
	}
	if len(all) != 4 {
		t.Fatalf("got %d servers across pages, want 4", len(all))
	}
	limited, err := client.SearchAll(context.Background(), "filesystem", 1)
	if err != nil || len(limited) != 3 {
		t.Fatalf("maxPages=1 gave %d servers, err %v", len(limited), err)
	}
}

func TestRemoteSchemaMismatchReturnsTypedError(t *testing.T) {
	cases := map[string]string{
		"no servers key":     `{"results":[],"metadata":{"count":0}}`,
		"servers not array":  `{"servers":{},"metadata":{}}`,
		"missing server obj": `{"servers":[{"name":"x"}],"metadata":{}}`,
		"empty name":         `{"servers":[{"server":{"name":"","version":"1"}}],"metadata":{}}`,
		"name wrong type":    `{"servers":[{"server":{"name":7,"version":"1"}}],"metadata":{}}`,
		"not json":           `<html>`,
	}
	for name, body := range cases {
		t.Run(name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write([]byte(body)) }))
			defer srv.Close()
			page, err := NewRemoteClient(RemoteOptions{BaseURL: srv.URL}).Search(context.Background(), "", "", 0)
			var schemaErr *RemoteSchemaError
			if !errors.As(err, &schemaErr) || !errors.Is(err, ErrRemoteSchema) {
				t.Fatalf("err = %v, want RemoteSchemaError", err)
			}
			if len(page.Servers) != 0 {
				t.Fatalf("partial result returned: %#v", page)
			}
		})
	}
}

func TestRemoteHTTPErrorIsNotCached(t *testing.T) {
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		http.Error(w, "boom", http.StatusBadGateway)
	}))
	defer srv.Close()
	client := NewRemoteClient(RemoteOptions{BaseURL: srv.URL})
	for range 2 {
		var httpErr *RemoteHTTPError
		if _, err := client.Search(context.Background(), "", "", 0); !errors.As(err, &httpErr) || httpErr.Status != 502 {
			t.Fatalf("err = %v", err)
		}
	}
	if hits.Load() != 2 {
		t.Fatalf("hits = %d, want 2 (errors must not be cached)", hits.Load())
	}
}

func TestRemoteCacheHitAndExpiry(t *testing.T) {
	var hits atomic.Int32
	srv := fixtureServer(t, &hits, nil)
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	client := NewRemoteClient(RemoteOptions{BaseURL: srv.URL, TTL: time.Minute, Now: func() time.Time { return now }})
	ctx := context.Background()
	for range 3 {
		if _, err := client.Search(ctx, "filesystem", "", 0); err != nil {
			t.Fatal(err)
		}
	}
	if hits.Load() != 1 {
		t.Fatalf("hits after cache reads = %d, want 1", hits.Load())
	}
	if _, err := client.Search(ctx, "other", "", 0); err != nil || hits.Load() != 2 {
		t.Fatalf("different query must miss cache: hits %d err %v", hits.Load(), err)
	}
	now = now.Add(59 * time.Second)
	_, _ = client.Search(ctx, "filesystem", "", 0)
	if hits.Load() != 2 {
		t.Fatalf("entry expired early, hits = %d", hits.Load())
	}
	now = now.Add(2 * time.Second)
	if _, err := client.Search(ctx, "filesystem", "", 0); err != nil || hits.Load() != 3 {
		t.Fatalf("entry should have expired: hits %d err %v", hits.Load(), err)
	}
}

func TestRemoteCacheReturnsIndependentCopies(t *testing.T) {
	srv := fixtureServer(t, nil, nil)
	client := NewRemoteClient(RemoteOptions{BaseURL: srv.URL})
	first, _ := client.Search(context.Background(), "x", "", 0)
	first.Servers[0].Name = "mutated"
	second, _ := client.Search(context.Background(), "x", "", 0)
	if second.Servers[0].Name == "mutated" {
		t.Fatal("cache leaked caller mutation")
	}
}
