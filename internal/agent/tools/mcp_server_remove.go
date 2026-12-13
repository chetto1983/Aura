package tools

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/chetto1983/aura/internal/approvaltext"
	"github.com/chetto1983/aura/internal/mcp"
)

var errMCPCardInvalid = errors.New("mcp_server: the approval card for this removal cannot be shown here, so it was not run. " +
	"Ask the operator to remove it in the cockpit, Governance → Server MCP")

// ReviewCall pins a removal to the server definition the card shows: the accept runs only while
// the server under that name still runs the same thing. Any other call, a caller who is not the
// operator, and a server that cannot be removed need no card; Execute answers them.
func (t *MCPServerTool) ReviewCall(ctx context.Context, raw json.RawMessage) (CallReview, error) {
	var a mcpServerArgs
	if json.Unmarshal(raw, &a) != nil || strings.TrimSpace(a.Action) != "remove" {
		return CallReview{}, nil
	}
	if _, err := t.operator(ctx); err != nil {
		return CallReview{}, nil
	}
	name := strings.TrimSpace(a.Name)
	server, err := t.removableServer(name)
	if err != nil {
		return CallReview{}, nil
	}
	digest := mcpRemoveDigest(name, server)
	question := mcpRemoveQuestion(name, server, digest)
	card, ok := approvaltext.LineCard(approvaltext.MCPRemoveKey, question, digest)
	if !ok {
		return CallReview{}, errMCPCardInvalid
	}
	args, err := json.Marshal(map[string]any{"action": "remove", "name": name, "digest": digest})
	if err != nil {
		return CallReview{}, fmt.Errorf("mcp_server: encode the reviewed call: %w", err)
	}
	return CallReview{Needed: true, Question: question, Presentation: card, ExecuteArgs: args}, nil
}

// remove runs the accepted removal once, and only of the server its card showed.
func (t *MCPServerTool) remove(ctx context.Context, raw json.RawMessage, a mcpServerArgs) (ToolResult, error) {
	if err := operatorPresent(ctx, "remove "+a.Name); err != nil {
		return ToolResult{}, err
	}
	actor, err := t.operator(ctx)
	if err != nil {
		return ToolResult{}, err
	}
	server, err := t.removableServer(a.Name)
	if err != nil {
		return ToolResult{}, err
	}
	if err := requireAdministratorAccept(ctx, "mcp_server", raw, "remove "+a.Name, t.Backend.MayAdminister, errMCPServerNotOperator); err != nil {
		return ToolResult{}, err
	}
	if a.Digest != mcpRemoveDigest(a.Name, server) {
		return ToolResult{}, notRunError(fmt.Sprintf("The removal of MCP server %q was approved, but the server changed since the card "+
			"was shown, so it was not run. Call it again if it is still needed.", a.Name))
	}
	if err := t.Backend.Remove(ctx, actor, a.Name); err != nil {
		return ToolResult{}, fmt.Errorf("mcp_server remove %s: %w", a.Name, err)
	}
	return NewResult(ctx, fmt.Sprintf("Removed MCP server %q and its stored credentials.\n", a.Name))
}

func (t *MCPServerTool) removableServer(name string) (mcp.ManagedServer, error) {
	server, ok := t.Backend.Servers().MCPServers[name]
	switch {
	case !ok:
		return mcp.ManagedServer{}, fmt.Errorf("mcp_server: %q is not installed; mcp_server action=list shows what is", name)
	case !t.Backend.RemovableServers()[name]:
		return mcp.ManagedServer{}, fmt.Errorf("mcp_server: %q is built into Aura and cannot be removed; "+
			"the operator can disable it in the cockpit, Governance → Server MCP", name)
	}
	return server, nil
}

// mcpRemoveDigest pins the whole definition the card stands for: launch, runtime and the names
// of the credentials it deletes. Values stay out: the card never shows them.
func mcpRemoveDigest(name string, s mcp.ManagedServer) string {
	keys := make([]string, 0, len(s.Env))
	for _, entry := range s.Env {
		key, _, _ := strings.Cut(entry, "=")
		keys = append(keys, key)
	}
	slices.Sort(keys)
	return approvalDigest("remove", name, s.URL, s.Command, strings.Join(s.Args, "\x00"),
		s.Type, s.Runtime.Kind, strings.Join(keys, "\x00"))
}

// mcpRemoveQuestion is the card approvaltext's MCPRemoveKey line card reads, line by line.
func mcpRemoveQuestion(name string, s mcp.ManagedServer, digest string) string {
	credentials := "none"
	if names := credentialNames(s); len(names) > 0 {
		credentials = strings.Join(names, ", ")
	}
	return strings.Join([]string{
		"Approve MCP server removal?",
		"server: " + strconv.Quote(name),
		"runs: " + strconv.Quote(shownLaunch(s)),
		"credentials deleted: " + credentials,
		"sha256: " + digest,
	}, "\n")
}
