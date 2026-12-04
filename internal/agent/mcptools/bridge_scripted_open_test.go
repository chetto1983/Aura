package mcptools

import (
	"context"
	"sync"
	"testing"

	sdkmcp "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/chetto1983/aura/internal/mcp"
)

// scriptedOpen is the redial seam driven directly against real in-memory SDK
// sessions: each open() call either fails with errs[i] (if scripted) or dials a
// brand-new server/client pair over a fresh net.Pipe — a genuine "restarted
// peer", not a hand-rolled double. No hand-written mcptools test double exists
// anywhere in this package (D-103).
type scriptedOpen struct {
	t     *testing.T
	build func() *sdkmcp.Server

	mu    sync.Mutex
	dials int
	errs  []error
}

func (f *scriptedOpen) open(_, handshakeCtx context.Context, o mcp.SessionOptions) (*sdkmcp.ClientSession, error) {
	f.mu.Lock()
	i := f.dials
	f.dials++
	var scriptedErr error
	if i < len(f.errs) {
		scriptedErr = f.errs[i]
	}
	f.mu.Unlock()
	if scriptedErr != nil {
		return nil, scriptedErr
	}

	server := f.build()
	clientTransport, serverTransport := sdkmcp.NewInMemoryTransports()
	serverSession, err := server.Connect(context.Background(), serverTransport, nil)
	if err != nil {
		return nil, err
	}
	f.t.Cleanup(func() { _ = serverSession.Close() })
	session, err := connectClient(handshakeCtx, clientTransport, o)
	if err != nil {
		return nil, err
	}
	// Close the client before the server (cleanups run last-in, first-out).
	// go-sdk v1.9.0 ServerSession.Close cancels only the subscriptions/listen
	// requests it has already registered. A listen that has arrived but is not
	// registered yet parks forever, and Close waits on it. That is the CI hang
	// of 2026-12-04. Closing the client breaks the pipe, which cancels every
	// in-flight request on the server side.
	f.t.Cleanup(func() { _ = session.Close() })
	return session, nil
}

func (f *scriptedOpen) dialCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.dials
}

func readOnlyLookupServer() *sdkmcp.Server {
	server := sdkmcp.NewServer(&sdkmcp.Implementation{Name: "fixture", Version: "0.0.1"}, nil)
	server.AddTool(mustTool("lookup", "Look something up.", nil, &sdkmcp.ToolAnnotations{ReadOnlyHint: true}), trivialToolHandler)
	return server
}
