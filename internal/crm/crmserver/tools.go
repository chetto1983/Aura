package crmserver

import (
	"bytes"
	"context"
	"encoding/json"
	"encoding/json/jsontext"
	"errors"
	"log/slog"
	"maps"
	"net/http"
	"slices"

	"github.com/google/jsonschema-go/jsonschema"
	"github.com/jackc/pgx/v5/pgconn"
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
	serveTool(server, tool, toSay, func(ctx context.Context, caller crm.Caller, _ http.Header, args arguments) (any, error) {
		return answer(ctx, caller, args)
	})
}

// serveTool is what every tool does: it reads the arguments, refuses those the tool does not declare, and
// writes the answer or, in the words of say, why there is none.
func serveTool(server *mcp.Server, tool *mcp.Tool, say func(ctx context.Context, asked string, err error) error,
	answer func(ctx context.Context, caller crm.Caller, headers http.Header, args arguments) (any, error)) {
	declared := slices.Sorted(maps.Keys(tool.InputSchema.(*jsonschema.Schema).Properties))
	server.AddTool(tool, func(ctx context.Context, request *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		refused := func(err error) (*mcp.CallToolResult, error) {
			result := &mcp.CallToolResult{}
			result.SetError(say(ctx, tool.Name, err))
			return result, nil
		}
		caller, _ := ctx.Value(callerKey{}).(crm.Caller)
		args, err := readArguments(request.Params.Arguments)
		if err == nil {
			err = args.declaredOnly(declared)
		}
		if err != nil {
			return refused(err)
		}
		var headers http.Header
		if request.Extra != nil {
			headers = request.Extra.Header
		}
		out, err := answer(ctx, caller, headers, args)
		if err != nil {
			return refused(err)
		}
		written, err := crm.PlainJSON(out)
		if err != nil {
			return refused(err)
		}
		return &mcp.CallToolResult{
			Content:           []mcp.Content{&mcp.TextContent{Text: string(written)}},
			StructuredContent: json.RawMessage(written),
		}, nil
	})
}

// queryCanceled is Postgres' code for a statement it gave up, here for running past its time.
const queryCanceled = "57014"

// errTooSlow is said for a read Postgres gave up: asked again as it is, it would fail again.
var errTooSlow = &crm.InputError{Text: "La lettura ha richiesto troppo tempo ed è stata interrotta: restringi il filtro, la ricerca o i giorni."}

// toSay is what a person is told of a failure: what they can correct in its words, anything else
// logged and not told.
func toSay(ctx context.Context, asked string, err error) error {
	if correctable, ok := errors.AsType[*crm.InputError](err); ok {
		return correctable
	}
	// A caller who hung up also cancels the statement, and nobody reads what is said to them.
	if ctx.Err() != nil {
		return errInternal
	}
	if refused, ok := errors.AsType[*pgconn.PgError](err); ok && refused.Code == queryCanceled {
		slog.Warn("crm: a read ran out of time", "asked", asked, "error", err)
		return errTooSlow
	}
	slog.Error("crm: a read failed", "asked", asked, "error", err)
	return errInternal
}

// readArguments reads a call's arguments, its numbers as they were written.
func readArguments(raw json.RawMessage) (arguments, error) {
	args := arguments{}
	if len(raw) == 0 {
		return args, nil
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	// What comes after the object would be ignored.
	if err := decoder.Decode(&args); err != nil || len(bytes.TrimSpace(raw[decoder.InputOffset():])) > 0 {
		return nil, &crm.InputError{Text: "Gli argomenti devono essere un oggetto JSON."}
	}
	// The decoder keeps the last of two equal names. In a filter the other would be a condition ignored.
	if !jsontext.Value(raw).IsValid(jsontext.AllowInvalidUTF8(true)) {
		return nil, &crm.InputError{Text: "Negli argomenti un nome compare due volte nello stesso oggetto: scrivilo una volta sola."}
	}
	return args, nil
}
