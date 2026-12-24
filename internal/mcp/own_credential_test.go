package mcp

import "testing"

func TestHasOwnCredential(t *testing.T) {
	for _, tc := range []struct {
		env  []string
		want bool
	}{
		{nil, false},
		{[]string{"MCP_BEARER_TOKEN=t"}, true},
		{[]string{"MCP_HEADER_X-Api-Key=k"}, true},
		{[]string{"MCP_HEADER_X-Api-Key="}, false},
		{[]string{"MCP_BEARER_TOKEN"}, false},
		{[]string{"MCP_OAUTH_CLIENT_ID=abc"}, false},
	} {
		if got := HasOwnCredential(tc.env); got != tc.want {
			t.Errorf("HasOwnCredential(%q) = %v, want %v", tc.env, got, tc.want)
		}
	}
}
