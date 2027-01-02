package failover

import "strings"

func ClassifyFailure(errText string, statusCode int, airCategory string) FailureClassification {
	lower := strings.ToLower(strings.TrimSpace(errText + " " + airCategory))

	if isQuotaText(lower) {
		return FailureClassification{
			Category:         FailureQuotaExhausted,
			EligibleFallback: true,
			RetrySameAllowed: false,
			Reason:           "Provider subscription/usage quota exhausted.",
		}
	}

	// Authentication failures must NEVER be misclassified as quota exhaustion.
	if statusCode == 401 || statusCode == 403 || containsAny(lower,
		"unauthorized", "invalid_api_key", "invalid api key", "authentication_error",
		"authentication required", "authentication failed", "not signed in",
		"sign in required", "login required", "token expired", "invalid_grant", "auth_error",
	) {
		return FailureClassification{
			Category:         FailureAuthError,
			EligibleFallback: false,
			RetrySameAllowed: false,
			Reason:           "Authentication error detected; requires re-login rather than quota failover.",
		}
	}

	if containsAny(lower, "usage window reset", "window reset", "reset_type") {
		return FailureClassification{
			Category:         FailureUsageWindowReset,
			EligibleFallback: false,
			RetrySameAllowed: true,
			Reason:           "Usage window has reset; same provider can be retried.",
		}
	}

	if statusCode == 429 || containsAny(lower, "rate_limit", "rate limit", "too many requests", "retry-after") {
		return FailureClassification{
			Category:         FailureRateLimited,
			EligibleFallback: true,
			RetrySameAllowed: true,
			Reason:           "Provider returned a rate-limit response.",
		}
	}

	if containsAny(lower, "context_length_exceeded", "context window", "maximum context length", "prompt is too long") {
		return FailureClassification{
			Category:         FailureContextExhausted,
			EligibleFallback: true,
			RetrySameAllowed: false,
			Reason:           "Context window exhausted; requires compaction or larger-context target.",
		}
	}

	if containsAny(lower, "tool_capability_mismatch", "does not support tools", "tools not supported", "function calling unsupported") {
		return FailureClassification{
			Category:         FailureToolMismatch,
			EligibleFallback: true,
			RetrySameAllowed: false,
			Reason:           "Selected model/provider lacks required tool capabilities.",
		}
	}

	if statusCode == 502 || statusCode == 503 || statusCode == 504 || containsAny(lower, "overloaded", "service unavailable", "temporary outage", "bad gateway") {
		return FailureClassification{
			Category:         FailureTemporaryOutage,
			EligibleFallback: true,
			RetrySameAllowed: true,
			Reason:           "Temporary provider outage.",
		}
	}

	// A bare "network" also appears in file names and sandbox messages, so only
	// the phrases that mean the provider was not reached count.
	if containsAny(lower, "connection refused", "connectionrefused", "dial tcp", "no such host", "failed to lookup address", "i/o timeout", "tls handshake",
		"network error", "network failure", "network is unreachable", "enetunreach", "econnrefused", "econnreset", "enotfound", "getaddrinfo",
		"unable to connect to api", "api error: connection error", "error sending request",
		"connection closed mid-response", "connection lost mid-response", "went to sleep mid-response",
	) {
		return FailureClassification{
			Category:         FailureNetworkFailure,
			EligibleFallback: false,
			RetrySameAllowed: true,
			Reason:           "Network failure communicating with provider.",
		}
	}

	return FailureClassification{
		Category:         FailureUnknown,
		EligibleFallback: false,
		RetrySameAllowed: false,
		Reason:           "Unclassified provider error.",
	}
}

// isQuotaText matches the limit messages the installed CLIs emit: Claude Code
// ("You've hit your limit", "You're out of extra usage", "Credit balance is
// too low", "spend limit reached") and Codex (usage_limit_reached,
// "You've hit your usage limit", *_credits_depleted).
func isQuotaText(lower string) bool {
	return containsAny(lower, "insufficient_quota", "quota exhausted", "quota_exhausted", "quota reached",
		"usage limit reached", "usage_limit_reached", "usage_limit_exceeded", "weekly limit", "session limit",
		"100% used", "allowance exhausted", "0% remaining", "out of credits", "out of extra usage",
		"credits_depleted", "credit balance is too low", "spend limit reached",
	) || strings.Contains(lower, "hit your") && strings.Contains(lower, "limit") && !strings.Contains(lower, "rate limit")
}

// limitNotices are how the CLIs' own limit notices begin when they arrive as
// the turn's reply instead of an error.
var limitNotices = []string{
	"you've hit your", "you're out of extra usage", "credit balance is too low",
	"usage_limit_reached", "claude ai usage limit reached", "spend limit reached",
}

// IsLimitMessage reports whether the reply of a turn that ended normally is a
// provider limit notice. Only the notices' own openings count, so a short
// answer that mentions a limit never moves the thread.
func IsLimitMessage(text string) bool {
	lower := strings.ToLower(strings.TrimSpace(strings.NewReplacer("’", "'").Replace(text)))
	if lower == "" || len(lower) > 300 {
		return false
	}
	for _, notice := range limitNotices {
		if strings.HasPrefix(lower, notice) {
			return true
		}
	}
	return false
}

func IsConsequentialCommand(command string) bool {
	lower := strings.ToLower(strings.TrimSpace(command))
	if lower == "" {
		return false
	}
	return containsAny(lower,
		"git push", "deploy", "kubectl apply", "terraform apply", "wrangler deploy", "vercel --prod",
		"rm -rf", "rm -r", "drop table", "drop database", "migrate", "psql ", "sqlite3 ",
		"stripe ", "sendgrid", "sendmail", "curl -x post", "curl -x delete",
	)
}

func containsAny(haystack string, needles ...string) bool {
	for _, n := range needles {
		if strings.Contains(haystack, n) {
			return true
		}
	}
	return false
}
