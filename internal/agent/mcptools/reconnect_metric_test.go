package mcptools

import (
	"context"
	"errors"
	"maps"
	"testing"
	"time"

	sdkmcp "github.com/modelcontextprotocol/go-sdk/mcp"
	"go.opentelemetry.io/otel/attribute"
	sdkmetric "go.opentelemetry.io/otel/sdk/metric"
	"go.opentelemetry.io/otel/sdk/metric/metricdata"

	mcpmanager "github.com/chetto1983/aura/internal/mcp/manager"
	"github.com/chetto1983/aura/internal/obs"
)

// reconnectCounts collects aura_mcp_reconnect_total as server/outcome → value.
func reconnectCounts(t *testing.T, reader *sdkmetric.ManualReader) map[[2]string]int64 {
	t.Helper()
	var rm metricdata.ResourceMetrics
	if err := reader.Collect(context.Background(), &rm); err != nil {
		t.Fatalf("collect: %v", err)
	}
	name := obs.MustDescriptor(obs.MCPReconnectsID).Name
	out := map[[2]string]int64{}
	for _, scope := range rm.ScopeMetrics {
		for _, m := range scope.Metrics {
			if m.Name != name {
				continue
			}
			sum, ok := m.Data.(metricdata.Sum[int64])
			if !ok {
				t.Fatalf("%s is %T, want an int64 sum", name, m.Data)
			}
			for _, p := range sum.DataPoints {
				server, _ := p.Attributes.Value(attribute.Key(obs.AttributeServer))
				outcome, _ := p.Attributes.Value(attribute.Key(obs.AttributeOutcome))
				out[[2]string{server.AsString(), outcome.AsString()}] += p.Value
			}
		}
	}
	return out
}

func countedMountedServer(t *testing.T, errs ...error) (*MountedServer, *sdkmetric.ManualReader) {
	t.Helper()
	reader := sdkmetric.NewManualReader()
	provider := sdkmetric.NewMeterProvider(sdkmetric.WithReader(reader))
	t.Cleanup(func() { _ = provider.Shutdown(context.Background()) })
	srv, _ := attachedMountedServer(t, readOnlyLookupServer, errs...)
	srv.reconnects = NewReconnectCounter(provider.Meter("mcp-reconnect-test"))
	srv.trackBridgedTools(bridgeTools("catalog", srv, []*sdkmcp.Tool{
		mustTool("lookup", "Look something up.", nil, &sdkmcp.ToolAnnotations{ReadOnlyHint: true}),
	}, time.Second))
	return srv, reader
}

// A redial that replaces a dead session counts redialled once. A redial that runs out of
// tries counts failed once, when the breaker opens, and never once per dial: the breaker is
// the moment the supervisor stops trying.
func TestRedialIsCounted(t *testing.T) {
	srv, reader := countedMountedServer(t)
	killLiveSession(t, srv)
	if _, err := srv.CallToolText(context.Background(), "lookup", nil); err != nil {
		t.Fatalf("call after the session died: %v", err)
	}
	got := reconnectCounts(t, reader)
	if want := map[[2]string]int64{{obs.ValueOther, ReconnectRedialled}: 1}; !maps.Equal(got, want) {
		t.Fatalf("after one redial counts = %v, want %v", got, want)
	}

	failOpen := errors.New("dial refused")
	srv, reader = countedMountedServer(t, failOpen, failOpen, failOpen)
	killLiveSession(t, srv)
	for i := range mcpRedialBreakerAfter {
		if _, err := srv.CallToolText(context.Background(), "lookup", nil); !errors.Is(err, failOpen) {
			t.Fatalf("failure %d: want the scripted dial error, got %v", i+1, err)
		}
		if i < mcpRedialBreakerAfter-1 {
			if got := reconnectCounts(t, reader); len(got) != 0 {
				t.Fatalf("after %d failed dials counts = %v, want none before the breaker opens", i+1, got)
			}
		}
		srv.mu.Lock()
		srv.nextRedialAfter = time.Time{}
		srv.mu.Unlock()
	}
	if _, err := srv.CallToolText(context.Background(), "lookup", nil); err == nil {
		t.Fatal("a call with the breaker open succeeded")
	}
	got = reconnectCounts(t, reader)
	if want := map[[2]string]int64{{obs.ValueOther, ReconnectFailed}: 1}; !maps.Equal(got, want) {
		t.Fatalf("after an exhausted redial counts = %v, want %v", got, want)
	}
}

// The server label is folded before it is counted: Aura's own sidecars keep their name, and
// the catalog still ships each of them under it.
func TestReconnectServerLabelIsFolded(t *testing.T) {
	reader := sdkmetric.NewManualReader()
	provider := sdkmetric.NewMeterProvider(sdkmetric.WithReader(reader))
	t.Cleanup(func() { _ = provider.Shutdown(context.Background()) })
	counter := NewReconnectCounter(provider.Meter("mcp-reconnect-label-test"))
	for _, name := range []string{"memory", "whatsapp", mcpmanager.MailServerName} {
		if _, ok := mcpmanager.LookupCatalog(name); !ok {
			t.Fatalf("the catalog no longer ships %q, which the server label keeps", name)
		}
		counter.Count(context.Background(), name, ReconnectLateMounted)
	}
	counter.Count(context.Background(), mcpmanager.CRMServerName, ReconnectLateMounted)
	counter.Count(context.Background(), "operator's own server", ReconnectLateMounted)
	// The retired calendar PIM is no sidecar of Aura's any more.
	counter.Count(context.Background(), "calendar", ReconnectLateMounted)

	got := reconnectCounts(t, reader)
	want := map[[2]string]int64{
		{"memory", ReconnectLateMounted}:       1,
		{"whatsapp", ReconnectLateMounted}:     1,
		{"mail", ReconnectLateMounted}:         1,
		{obs.ValueOther, ReconnectLateMounted}: 3,
	}
	if !maps.Equal(got, want) {
		t.Fatalf("counts = %v, want %v", got, want)
	}
}
