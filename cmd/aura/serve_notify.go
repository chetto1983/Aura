package main

// serve_notify.go wires the scheduler notifier (cron.Notifier) onto the live runtime: the
// MCP tool mounted from the WhatsApp recipe, and where each identity itself is reached (the
// WhatsApp number it paired). One notifier both delivers at fire time and answers the `task`
// tool's schedule-time route check.

import (
	"context"
	"encoding/json"
	"fmt"
	"sync/atomic"

	"github.com/chetto1983/aura/internal/agent/tools"
	"github.com/chetto1983/aura/internal/config"
	"github.com/chetto1983/aura/internal/cron"
	"github.com/chetto1983/aura/internal/whatsappbridge"
)

// schedulerNotifySessionID is a valid, reserved UUID naming the scheduler's own tool calls,
// mirroring toolPipeSessionID. A bridged MCP tool builds its result through
// tools.NewResult, which refuses to run without a tool-call context: measured 2026-10-05,
// a WhatsApp reminder was SENT and then reported failed, so each retry sent it again.
const schedulerNotifySessionID = "00000000-0000-0000-0000-000000000044"

// schedulerNotifyCallSeq names each self-send. The id would name a sidecar file if a result
// outgrew the preview cap, so two sends must not share one.
var schedulerNotifyCallSeq atomic.Uint64

// newSchedulerNotifier is the notifier the scheduler delivers through and the `task` tool
// checks a route against before persisting.
func newSchedulerNotifier(cfg *config.Config, reg *tools.Registry) cron.Notifier {
	own := ownAddresses{whatsapp: whatsappbridge.New(cfg.WhatsAppBridgeURL, cfg.WhatsAppBridgeToken)}
	return cron.NewNotifier(selfSendResolver{reg: reg, runDir: cfg.RunDir, previewCap: cfg.ToolPreviewCap}, own)
}

// selfSendResolver finds the tool a route rides by the managed recipe the bridge mounted
// it from, never by its registered name, which the bridge may truncate and hash.
type selfSendResolver struct {
	reg        *tools.Registry
	runDir     string
	previewCap int
}

func (r selfSendResolver) Resolve(recipe, tool string) (cron.SelfSendTool, bool) {
	if r.reg == nil {
		return nil, false
	}
	t, ok := r.reg.ByTrustedRecipe(recipe, tool)
	if !ok {
		return nil, false
	}
	return selfSendTool{tool: t, runDir: r.runDir, previewCap: r.previewCap}, true
}

// selfSendTool executes a resolved MCP tool with the arguments the notifier built. An
// Execute error, including a result the MCP server flagged as failed, is undelivered.
type selfSendTool struct {
	tool       tools.Tool
	runDir     string
	previewCap int
}

func (s selfSendTool) Send(ctx context.Context, args json.RawMessage) error {
	if _, err := s.tool.Execute(s.callContext(ctx), args); err != nil {
		return fmt.Errorf("mcp self-send %q: %w", s.tool.Spec().Name, err)
	}
	return nil
}

func (s selfSendTool) callContext(ctx context.Context) context.Context {
	callID := fmt.Sprintf("scheduler-notify-%d", schedulerNotifyCallSeq.Add(1))
	return tools.WithToolCallContext(ctx, schedulerNotifySessionID, callID, s.runDir, s.previewCap)
}

// ownAddresses reads where an identity itself is reached on an external route.
type ownAddresses struct {
	whatsapp whatsappbridge.Client
}

func (a ownAddresses) OwnAddress(ctx context.Context, route cron.NotifyRoute, identityID string) (string, error) {
	if route != cron.RouteWhatsApp {
		return "", fmt.Errorf("route %s addresses no one", route)
	}
	return a.whatsapp.LinkedNumber(ctx, identityID)
}
