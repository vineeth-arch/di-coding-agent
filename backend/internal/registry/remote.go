package registry

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Remote discovery against the official MCP Registry API
// (https://registry.modelcontextprotocol.io, GET /v0/servers). Listing only:
// nothing here installs or runs a server.

const (
	DefaultRemoteBaseURL = "https://registry.modelcontextprotocol.io"
	DefaultRemoteTTL     = 10 * time.Minute
	defaultRemoteLimit   = 30
	maxRemoteBody        = 4 << 20
	maxRemoteLimit       = 100
	maxRemotePages       = 50
	maxRemoteCacheItems  = 256
	maxRemoteErrBody     = 4 << 10
)

// ErrRemoteSchema is matched by errors.Is for any RemoteSchemaError.
var ErrRemoteSchema = errors.New("registry response does not match the pinned schema")

// RemoteSchemaError means the response was not the shape this client pins.
type RemoteSchemaError struct{ Reason string }

func (e *RemoteSchemaError) Error() string        { return ErrRemoteSchema.Error() + ": " + e.Reason }
func (e *RemoteSchemaError) Is(target error) bool { return target == ErrRemoteSchema }

// RemoteHTTPError is a non-200 answer from the registry.
type RemoteHTTPError struct {
	Status int
	Body   string
}

func (e *RemoteHTTPError) Error() string {
	return fmt.Sprintf("registry returned HTTP %d: %s", e.Status, e.Body)
}

type RemotePackage struct {
	RegistryType string `json:"registry_type"`
	Identifier   string `json:"identifier"`
	Version      string `json:"version,omitempty"`
	RuntimeHint  string `json:"runtime_hint,omitempty"`
	Transport    string `json:"transport"`
}

type RemoteEndpoint struct {
	Transport string `json:"transport"`
	URL       string `json:"url"`
}

type RemoteServer struct {
	Name          string           `json:"name"`
	Description   string           `json:"description,omitempty"`
	Version       string           `json:"version"`
	RepositoryURL string           `json:"repository_url,omitempty"`
	Packages      []RemotePackage  `json:"packages,omitempty"`
	Remotes       []RemoteEndpoint `json:"remotes,omitempty"`
	// IsRemote: hosted endpoint(s) exist. IsLocal: a package must be run locally.
	IsRemote bool `json:"is_remote"`
	IsLocal  bool `json:"is_local"`
}

// TransportTypes lists the distinct transports across packages and remotes.
func (s RemoteServer) TransportTypes() []string {
	var out []string
	for _, p := range s.Packages {
		if p.Transport != "" && !slices.Contains(out, p.Transport) {
			out = append(out, p.Transport)
		}
	}
	for _, r := range s.Remotes {
		if r.Transport != "" && !slices.Contains(out, r.Transport) {
			out = append(out, r.Transport)
		}
	}
	return out
}

type RemotePage struct {
	Servers    []RemoteServer `json:"servers"`
	NextCursor string         `json:"next_cursor,omitempty"`
}

type RemoteOptions struct {
	BaseURL string
	// HTTPClient, if supplied, must set its own Timeout (or the caller must
	// pass a ctx with a deadline); the default client has a 20 s timeout.
	HTTPClient *http.Client
	TTL        time.Duration
	Now        func() time.Time
	UserAgent  string
}

type RemoteClient struct {
	base      string
	http      *http.Client
	ttl       time.Duration
	now       func() time.Time
	userAgent string

	mu    sync.Mutex
	cache map[string]cachedPage
}

type cachedPage struct {
	page    RemotePage
	expires time.Time
}

func NewRemoteClient(opts RemoteOptions) *RemoteClient {
	c := &RemoteClient{
		base: strings.TrimRight(opts.BaseURL, "/"), http: opts.HTTPClient, ttl: opts.TTL, now: opts.Now,
		userAgent: opts.UserAgent, cache: map[string]cachedPage{},
	}
	if c.base == "" {
		c.base = DefaultRemoteBaseURL
	}
	if c.http == nil {
		c.http = &http.Client{Timeout: 20 * time.Second}
	}
	if c.ttl <= 0 {
		c.ttl = DefaultRemoteTTL
	}
	if c.now == nil {
		c.now = time.Now
	}
	if c.userAgent == "" {
		c.userAgent = "DesignInsaeitAgent-registry-client"
	}
	return c
}

// Search returns one page of latest-version servers matching query. An empty
// cursor starts from the beginning; limit <= 0 uses the default page size.
func (c *RemoteClient) Search(ctx context.Context, query, cursor string, limit int) (RemotePage, error) {
	if limit <= 0 {
		limit = defaultRemoteLimit
	}
	limit = min(limit, maxRemoteLimit)
	params := url.Values{"limit": {strconv.Itoa(limit)}, "version": {"latest"}}
	if query = strings.TrimSpace(query); query != "" {
		params.Set("search", query)
	}
	if cursor != "" {
		params.Set("cursor", cursor)
	}
	endpoint := c.base + "/v0/servers?" + params.Encode()

	c.mu.Lock()
	if hit, ok := c.cache[endpoint]; ok && c.now().Before(hit.expires) {
		c.mu.Unlock()
		return clonePage(hit.page), nil
	}
	c.mu.Unlock()

	page, err := c.fetch(ctx, endpoint)
	if err != nil {
		return RemotePage{}, err
	}
	c.mu.Lock()
	c.store(endpoint, page)
	c.mu.Unlock()
	return page, nil
}

// store sweeps expired entries and evicts oldest-first beyond the cap. Caller holds c.mu.
func (c *RemoteClient) store(endpoint string, page RemotePage) {
	now := c.now()
	for key, item := range c.cache {
		if !now.Before(item.expires) {
			delete(c.cache, key)
		}
	}
	c.cache[endpoint] = cachedPage{page: clonePage(page), expires: now.Add(c.ttl)}
	for len(c.cache) > maxRemoteCacheItems {
		oldest, first := "", true
		var oldestAt time.Time
		for key, item := range c.cache {
			if first || item.expires.Before(oldestAt) {
				oldest, oldestAt, first = key, item.expires, false
			}
		}
		delete(c.cache, oldest)
	}
}

// SearchAll follows cursors for at most maxPages pages (1..50). A cursor that
// repeats is a RemoteSchemaError.
func (c *RemoteClient) SearchAll(ctx context.Context, query string, maxPages int) ([]RemoteServer, error) {
	var all []RemoteServer
	cursor := ""
	seen := map[string]bool{"": true}
	for range min(max(maxPages, 1), maxRemotePages) {
		page, err := c.Search(ctx, query, cursor, 0)
		if err != nil {
			return nil, err
		}
		all = append(all, page.Servers...)
		if cursor = page.NextCursor; cursor == "" {
			break
		}
		if seen[cursor] {
			return nil, &RemoteSchemaError{Reason: "cursor did not advance"}
		}
		seen[cursor] = true
	}
	return all, nil
}

func (c *RemoteClient) fetch(ctx context.Context, endpoint string) (RemotePage, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return RemotePage{}, err
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", c.userAgent)
	resp, err := c.http.Do(req)
	if err != nil {
		return RemotePage{}, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		errBody, _ := io.ReadAll(io.LimitReader(resp.Body, maxRemoteErrBody))
		return RemotePage{}, &RemoteHTTPError{Status: resp.StatusCode, Body: truncate(string(errBody), 200)}
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxRemoteBody+1))
	if err != nil {
		return RemotePage{}, err
	}
	if len(body) > maxRemoteBody {
		return RemotePage{}, &RemoteSchemaError{Reason: "response too large"}
	}
	return parseRemotePage(body)
}

func truncate(s string, n int) string {
	if len(s) > n {
		return s[:n]
	}
	return s
}

// Wire shape observed from the live API (see testdata/registry_servers.json):
//
//	{"servers":[{"server":{name,description,version,repository{url,source},
//	  packages[{registryType,identifier,version,runtimeHint,transport{type}}],
//	  remotes[{type,url}]},"_meta":{...}}],"metadata":{"nextCursor","count"}}
type wirePage struct {
	Servers  *[]wireEntry `json:"servers"`
	Metadata *struct {
		NextCursor string `json:"nextCursor"`
	} `json:"metadata"`
}

type wireEntry struct {
	Server *struct {
		Name        *string `json:"name"`
		Description string  `json:"description"`
		Version     string  `json:"version"`
		Repository  *struct {
			URL string `json:"url"`
		} `json:"repository"`
		Packages []struct {
			RegistryType string `json:"registryType"`
			Identifier   string `json:"identifier"`
			Version      string `json:"version"`
			RuntimeHint  string `json:"runtimeHint"`
			Transport    struct {
				Type string `json:"type"`
			} `json:"transport"`
		} `json:"packages"`
		Remotes []struct {
			Type string `json:"type"`
			URL  string `json:"url"`
		} `json:"remotes"`
	} `json:"server"`
}

func parseRemotePage(body []byte) (RemotePage, error) {
	var wire wirePage
	if err := json.Unmarshal(body, &wire); err != nil {
		return RemotePage{}, &RemoteSchemaError{Reason: err.Error()}
	}
	if wire.Servers == nil {
		return RemotePage{}, &RemoteSchemaError{Reason: `missing "servers" array`}
	}
	if wire.Metadata == nil {
		return RemotePage{}, &RemoteSchemaError{Reason: `missing "metadata" object`}
	}
	page := RemotePage{NextCursor: wire.Metadata.NextCursor, Servers: make([]RemoteServer, 0, len(*wire.Servers))}
	for i, entry := range *wire.Servers {
		s := entry.Server
		if s == nil || s.Name == nil || strings.TrimSpace(*s.Name) == "" {
			return RemotePage{}, &RemoteSchemaError{Reason: fmt.Sprintf("servers[%d].server.name missing", i)}
		}
		out := RemoteServer{Name: *s.Name, Description: s.Description, Version: s.Version}
		if s.Repository != nil {
			out.RepositoryURL = s.Repository.URL
		}
		for _, p := range s.Packages {
			out.Packages = append(out.Packages, RemotePackage{RegistryType: p.RegistryType, Identifier: p.Identifier, Version: p.Version, RuntimeHint: p.RuntimeHint, Transport: p.Transport.Type})
		}
		for _, r := range s.Remotes {
			out.Remotes = append(out.Remotes, RemoteEndpoint{Transport: r.Type, URL: r.URL})
		}
		out.IsRemote, out.IsLocal = len(out.Remotes) > 0, len(out.Packages) > 0
		page.Servers = append(page.Servers, out)
	}
	return page, nil
}

func clonePage(p RemotePage) RemotePage {
	out := RemotePage{NextCursor: p.NextCursor, Servers: slices.Clone(p.Servers)}
	for i := range out.Servers {
		out.Servers[i].Packages = slices.Clone(out.Servers[i].Packages)
		out.Servers[i].Remotes = slices.Clone(out.Servers[i].Remotes)
	}
	return out
}
