package privacy

import (
	"net/netip"
	"net/url"
	"strings"
)

// loopbackURL reports whether raw points at this machine. It parses the URL
// literally and never resolves DNS, so look-alike names such as
// localhost.evil.com or 127.0.0.1.nip.io are not loopback. URLs carrying
// userinfo are rejected outright because they are a common spoofing vector.
func loopbackURL(raw string) bool {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return false
	}
	if !strings.Contains(raw, "://") {
		raw = "http://" + raw
	}
	u, err := url.Parse(raw)
	if err != nil || u.User != nil {
		return false
	}
	switch strings.ToLower(u.Scheme) {
	case "http", "https", "ws", "wss":
	default:
		return false
	}
	return loopbackHost(u.Hostname())
}

func loopbackHost(host string) bool {
	host = strings.ToLower(strings.TrimSuffix(host, "."))
	if host == "" {
		return false
	}
	if host == "localhost" {
		return true
	}
	addr, err := netip.ParseAddr(host)
	if err != nil || addr.Zone() != "" {
		return false
	}
	return addr.Unmap().IsLoopback()
}

// safeURL strips userinfo, query and fragment so a URL can be logged.
func safeURL(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	probe := raw
	if !strings.Contains(probe, "://") {
		probe = "http://" + probe
	}
	u, err := url.Parse(probe)
	if err != nil || u.Host == "" {
		return "(unparseable url)"
	}
	u.User, u.RawQuery, u.Fragment, u.ForceQuery = nil, "", "", false
	out := u.String()
	if !strings.Contains(raw, "://") {
		out = strings.TrimPrefix(out, "http://")
	}
	return out
}
