package crmserver

import (
	"bytes"
	"context"
	"encoding/json"
	"encoding/json/jsontext"
	"errors"
	"log/slog"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/chetto1983/aura/internal/crm"
)

// errInternal is all a caller learns of a failure that is not theirs. The log has the rest.
var errInternal = errors.New("Il CRM non è riuscito a rispondere, riprova tra poco.") //nolint:staticcheck,revive // read by people, in the cockpit

// handler answers one tool call for a person. A *crm.InputError it returns is said to them.
type handler func(ctx context.Context, caller crm.Caller, args arguments) (any, error)

// addReadTool serves a tool that changes nothing, whose answer is JSON. The arguments reach the
// handler as they were sent: a schema checked before it would refuse `"per_page": "2"`, and in
// English. The answer is written once, so the order of its names is kept.
func addReadTool(server *mcp.Server, tool *mcp.Tool, answer handler) {
	closed := false
	tool.Annotations = &mcp.ToolAnnotations{ReadOnlyHint: true, IdempotentHint: true, DestructiveHint: &closed, OpenWorldHint: &closed}
	server.AddTool(tool, func(ctx context.Context, request *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		caller, _ := ctx.Value(callerKey{}).(crm.Caller)
		args, err := readArguments(request.Params.Arguments)
		if err != nil {
			return refused(ctx, tool.Name, err), nil
		}
		out, err := answer(ctx, caller, args)
		if err != nil {
			return refused(ctx, tool.Name, err), nil
		}
		written, err := json.Marshal(out)
		if err != nil {
			return refused(ctx, tool.Name, err), nil
		}
		return &mcp.CallToolResult{
			Content:           []mcp.Content{&mcp.TextContent{Text: string(written)}},
			StructuredContent: json.RawMessage(written),
		}, nil
	})
}

// refused is the one way a tool says no: what the person can correct in its words, anything else
// logged and not told.
func refused(ctx context.Context, tool string, err error) *mcp.CallToolResult {
	said := errInternal
	if correctable, ok := errors.AsType[*crm.InputError](err); ok {
		said = correctable
	} else if ctx.Err() == nil {
		slog.Error("crm: a tool failed", "tool", tool, "error", err)
	}
	result := &mcp.CallToolResult{}
	result.SetError(said)
	return result
}

// readArguments reads a call's arguments, its numbers as they were written.
func readArguments(raw json.RawMessage) (arguments, error) {
	args := arguments{}
	if len(raw) == 0 {
		return args, nil
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	if err := decoder.Decode(&args); err != nil {
		return nil, &crm.InputError{Text: "Gli argomenti devono essere un oggetto JSON."}
	}
	// The decoder keeps the last of two equal names. In a filter the other would be a condition ignored.
	if !jsontext.Value(raw).IsValid(jsontext.AllowInvalidUTF8(true)) {
		return nil, &crm.InputError{Text: "Negli argomenti un nome compare due volte nello stesso oggetto: scrivilo una volta sola."}
	}
	return args, nil
}
