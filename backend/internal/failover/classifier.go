package failover

import "strings"

func ClassifyFailure(errText string, statusCode int, airCategory string) FailureClassification {
	lower := strings.ToLower(strings.TrimSpace(errText + " " + airCategory))

	// Authentication failures must NEVER be misclassified as quota exhaustion.
	if statusCode == 401 || statusCode == 403 || containsAny(lower,
		"unauthorized", "invalid_api_key", "invalid api key", "authentication",
		"not signed in", "sign in required", "login required", "token expired",
		"forbidden", "invalid_grant", "auth_error",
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

	if containsAny(lower, "insufficient_quota", "quota exhausted", "quota_exhausted",
		"usage limit reached", "weekly limit", "session limit", "100% used",
		"allowance exhausted", "0% remaining", "out of credits",
	) {
		return FailureClassification{
			Category:         FailureQuotaExhausted,
			EligibleFallback: true,
			RetrySameAllowed: false,
			Reason:           "Provider subscription/usage quota exhausted.",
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

	if containsAny(lower, "connection refused", "dial tcp", "no such host", "network", "i/o timeout", "tls handshake") {
		return FailureClassification{
			Category:         FailureNetworkFailure,
			EligibleFallback: true,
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
