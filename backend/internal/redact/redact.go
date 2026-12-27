// Package redact removes credentials from text that leaves the app
// (handoff packets, session exports). One pattern set for every exporter.
package redact

import "regexp"

var (
	tokenPattern     = regexp.MustCompile(`(?i)(sk-[a-z0-9_-]{10,}|ghp_[a-z0-9]{10,}|github_pat_[a-z0-9_]{10,}|xox[abpr]-[a-z0-9-]{10,}|AIza[0-9A-Za-z_-]{16,}|\bya29\.[A-Za-z0-9._\-]+|\b1//[A-Za-z0-9._\-]{10,}|\beyJ[a-z0-9_-]{10,}\.eyJ[a-z0-9_-]{10,}\.[a-z0-9_-]{10,})`)
	awsKeyPattern    = regexp.MustCompile(`\b(?:AKIA|ASIA)[0-9A-Z]{16}\b`)
	privateKey       = regexp.MustCompile(`-----BEGIN [A-Z ]*PRIVATE KEY(?: BLOCK)?-----(?s:.*?)(?:-----END [A-Z ]*PRIVATE KEY(?: BLOCK)?-----|\z)`)
	bearerPattern    = regexp.MustCompile(`(?i)(bearer\s+)[A-Za-z0-9._~+/\-]{8,}=*`)
	jsonFieldPattern = regexp.MustCompile(`(?i)("(?:(?:access|refresh|id)_token|client_secret|api_key|apikey|password|secret)"\s*:\s*")[^"]+(")`)
	assignPattern    = regexp.MustCompile(`(?i)\b((?:api[_-]?key|password|passwd|secret|token|client_secret)\s*[=:]\s*)["']?[^\s"'&]{6,}["']?`)
)

// Text replaces known credential shapes with [REDACTED].
func Text(s string) string {
	s = privateKey.ReplaceAllString(s, "[REDACTED PRIVATE KEY]")
	s = awsKeyPattern.ReplaceAllString(s, "[REDACTED]")
	s = jsonFieldPattern.ReplaceAllString(s, `${1}[REDACTED]${2}`)
	s = bearerPattern.ReplaceAllString(s, `${1}[REDACTED]`)
	s = assignPattern.ReplaceAllString(s, `${1}[REDACTED]`)
	return tokenPattern.ReplaceAllString(s, "[REDACTED]")
}
