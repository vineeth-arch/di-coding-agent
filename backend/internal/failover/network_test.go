package failover

import "testing"

// What the installed CLIs say when the provider cannot be reached, and what
// only mentions a network.
func TestClassifyFailureRecognisesAnUnreachableProvider(t *testing.T) {
	for _, text := range []string{
		"API Error: Unable to connect to API (ConnectionRefused)",
		"API Error: Connection error.",
		"getaddrinfo ENOTFOUND api.anthropic.com",
		"connect ENETUNREACH 1.2.3.4:443",
		"stream disconnected before completion: error sending request for url (https://chatgpt.com/backend-api/codex/responses)",
		"network error",
	} {
		if c := ClassifyFailure(text, 0, ""); c.Category != FailureNetworkFailure || c.EligibleFallback {
			t.Errorf("%q = %+v", text, c)
		}
	}
	for _, text := range []string{"could not parse network.yaml", "sandbox network access is disabled by policy"} {
		if c := ClassifyFailure(text, 0, ""); c.Category != FailureUnknown {
			t.Errorf("%q = %+v", text, c)
		}
	}
}
