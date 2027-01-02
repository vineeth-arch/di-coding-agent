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
		"stream disconnected before completion: failed to lookup address information: nodename nor servname provided, or not known",
		"network error",
		// As Claude Code 2.1 wrote them.
		"API Error: Can't reach the API server — check your internet or DNS (ENOTFOUND)",
		"API Error: Connection dropped (ECONNRESET). A VPN, firewall, or security software can cause this. Check those or switch networks, then try again.",
		"API Error: Connection closed mid-response. The response above may be incomplete.",
		"API Error: Connection lost mid-response. The response above may be incomplete.",
		"API Error: Your computer went to sleep mid-response. The response above may be incomplete.",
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
