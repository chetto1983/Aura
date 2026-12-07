package mcptools

import (
	"context"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/metric"

	"github.com/chetto1983/aura/internal/obs"
)

// The outcomes aura_mcp_reconnect_total counts.
const (
	// ReconnectRedialled is a mounted server whose dead session the supervisor replaced.
	ReconnectRedialled = "redialled"
	// ReconnectLateMounted is a server that failed to mount at start and mounted later.
	ReconnectLateMounted = "late_mounted"
	// ReconnectFailed is a redial that ran out of tries: the moment its breaker opens.
	ReconnectFailed = "failed"
)

// ReconnectCounter counts aura_mcp_reconnect_total, the one owner of that instrument.
type ReconnectCounter struct {
	counter metric.Int64Counter
}

// processReconnects is the counter every mounted server and the live mounter count on.
var processReconnects = NewReconnectCounter(otel.Meter("github.com/chetto1983/aura/internal/agent/mcptools"))

// NewReconnectCounter builds the reconnect counter on meter; a test hands its own.
func NewReconnectCounter(meter metric.Meter) ReconnectCounter {
	descriptor := obs.MustDescriptor(obs.MCPReconnectsID)
	counter, err := meter.Int64Counter(
		descriptor.Name, metric.WithDescription(descriptor.Description), metric.WithUnit(descriptor.Unit))
	if err != nil {
		panic(err)
	}
	return ReconnectCounter{counter: counter}
}

// ProcessReconnects returns the process-wide reconnect counter.
func ProcessReconnects() ReconnectCounter {
	return processReconnects
}

// Count adds one reconnect of server with outcome. The server name is folded first.
func (r ReconnectCounter) Count(ctx context.Context, server, outcome string) {
	r.counter.Add(ctx, 1, metric.WithAttributes(
		attribute.String(string(obs.AttributeServer), obs.FoldAttribute(obs.AttributeServer, server)),
		attribute.String(string(obs.AttributeOutcome), obs.NormalizeAttribute(obs.AttributeOutcome, outcome)),
	))
}
