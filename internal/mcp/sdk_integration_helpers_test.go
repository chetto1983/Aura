//go:build whatsapp_integration

// Harness for the whatsapp_integration tier (D-110's "prove the real wire" tier), kept apart
// from the tier's own file so the tier reads as its assertions.
package mcp

import (
	"context"
	"testing"

	sdkmcp "github.com/modelcontextprotocol/go-sdk/mcp"
)

// drainSDKToolsForTest lists a REAL sidecar's tools through DrainTools, the production
// path, so pagination is checked against the sidecar and not just a fixture.
func drainSDKToolsForTest(t *testing.T, ctx context.Context, session *sdkmcp.ClientSession) []*sdkmcp.Tool {
	t.Helper()
	tools, err := DrainTools(ctx, session)
	if err != nil {
		t.Fatalf("tools/list: %v", err)
	}
	return tools
}
