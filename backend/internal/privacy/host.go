package privacy

import (
	"net/netip"
	"net/url"
	"strings"
	"unicode"
)

const maxFieldRunes = 128

// loopbackURL reports whether raw points at this machine. It parses the URL
// literally and never resolves DNS, so look-alike names such as
// localhost.evil.com or 127.0.0.1.nip.io are not loopback. URLs carrying
// userinfo are rejected outright because they are a common spoofing vector.
// allowSchemeless lets "localhost:11434" through; it is for provider BaseURLs
// only. MCP URLs must carry an explicit scheme.
func loopbackURL(raw string, allowSchemeless bool) bool {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return false
	}
	if !strings.Contains(raw, "://") {
		if !allowSchemeless {
			return false
		}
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

// loopbackHost: only the name "localhost" may carry a trailing dot. An IP
// literal with one (127.0.0.1.) fails ParseAddr and is rejected.
func loopbackHost(host string) bool {
	host = strings.ToLower(host)
	if host == "" {
		return false
	}
	if strings.TrimSuffix(host, ".") == "localhost" {
		return true
	}
	addr, err := netip.ParseAddr(host)
	if err != nil || addr.Zone() != "" {
		return false
	}
	return addr.Unmap().IsLoopback()
}

// safeURL returns scheme://host:port only: no userinfo, path, query or
// fragment, any of which can carry secrets.
func safeURL(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	schemeless := !strings.Contains(raw, "://")
	probe := raw
	if schemeless {
		probe = "http://" + probe
	}
	u, err := url.Parse(probe)
	if err != nil || u.Host == "" {
		return "(unparseable url)"
	}
	if schemeless {
		return clean(u.Host)
	}
	return clean(u.Scheme + "://" + u.Host)
}

// clean strips control characters and caps the value at 128 runes so logged
// and returned text cannot forge log lines or grow without bound.
func clean(s string) string {
	var b strings.Builder
	n := 0
	for _, r := range s {
		if unicode.IsControl(r) {
			continue
		}
		if n++; n > maxFieldRunes {
			break
		}
		b.WriteRune(r)
	}
	return b.String()
}
