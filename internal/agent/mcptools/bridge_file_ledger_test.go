package mcptools

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/google/uuid"
	sdkmcp "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/chetto1983/aura/internal/agent"
	"github.com/chetto1983/aura/internal/agent/agenttest"
	"github.com/chetto1983/aura/internal/agent/tools"
	"github.com/chetto1983/aura/internal/config"
	"github.com/chetto1983/aura/internal/gateway"
	"github.com/chetto1983/aura/internal/idempotency"
	"github.com/chetto1983/aura/internal/identityctx"
	"github.com/chetto1983/aura/internal/llm"
	"github.com/chetto1983/aura/internal/toolinvocations"
)

const fileOwner = "11111111-1111-4111-8111-111111111111"

// ledgerRows keeps what the gateway would store of each call.
type ledgerRows struct {
	mu   sync.Mutex
	rows []toolinvocations.Event
}

func (l *ledgerRows) Insert(_ context.Context, e toolinvocations.Event) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.rows = append(l.rows, e)
	return nil
}

func (l *ledgerRows) Reserve(ctx context.Context, e toolinvocations.Event) (bool, *toolinvocations.Event, error) {
	return true, nil, l.Insert(ctx, e)
}

func (l *ledgerRows) GetEnd(context.Context, string, string, string) (*toolinvocations.Event, error) {
	return nil, nil
}

// operationRows is the operation registry by key, as its table is: a key it holds answers with what
// the first call left there.
type operationRows struct {
	mu   sync.Mutex
	rows map[idempotency.OperationKey]*idempotency.ReplayResult
}

func (o *operationRows) Begin(_ context.Context, r idempotency.BeginRequest) (idempotency.BeginDecision, error) {
	o.mu.Lock()
	defer o.mu.Unlock()
	if result, held := o.rows[r.Operation]; held {
		if result == nil {
			return idempotency.BeginDecision{Decision: idempotency.DecisionIndeterminate}, nil
		}
		return idempotency.BeginDecision{Decision: idempotency.DecisionReplay, Replay: result}, nil
	}
	o.rows[r.Operation] = nil
	return idempotency.BeginDecision{Decision: idempotency.DecisionAcquired, ClaimToken: 1}, nil
}

func (o *operationRows) Complete(_ context.Context, r idempotency.CompleteRequest) error {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.rows[r.Operation] = &r.Result
	return nil
}

func (o *operationRows) MarkIndeterminate(context.Context, idempotency.OperationKey, [32]byte, idempotency.ClaimToken) error {
	return nil
}

// alwaysGranted is a person who answered "always" to every tool.
type alwaysGranted struct{}

func (alwaysGranted) Grant(context.Context, string, string, string, string, string) error { return nil }

func (alwaysGranted) Has(context.Context, string, string, string) (bool, error) { return true, nil }

// overwrite stands for the command that changes the file between two calls.
type overwrite struct{ change func() }

func (overwrite) Spec() tools.Spec {
	return tools.Spec{
		Name: "overwrite", Summary: "Change the file.", Parameters: emptyObjectSchema, Mutating: true,
		OperationScope: tools.OperationScopeAgent, OperationNormalizer: tools.OperationNormalizerCanonical, ReplayPolicy: tools.ReplayToolResult,
	}
}

func (o overwrite) Execute(context.Context, json.RawMessage) (tools.ToolResult, error) {
	o.change()
	return tools.ToolResult{Preview: "changed"}, nil
}

// fileTurn is a real agent, over a real gateway and an in-memory MCP server whose tool takes files, for
// a person who answered "always" or, with asked, one who is shown a card.
type fileTurn struct {
	box  *fileBox
	meta sdkmcp.Meta
	// properties is what the tool takes, {to, content} when nil.
	properties map[string]any
	asked      bool
	change     func()
	ledger     ledgerRows
	operations operationRows
	// quote makes the server's answer repeat the content it got, and refuse makes that answer an error.
	quote, refuse bool
	// received is the content of each call the server got, in order, and calls its arguments.
	received []string
	calls    []json.RawMessage
	client   *agenttest.FakeClient

	registry *tools.Registry
	gate     *gateway.Gateway
	// sendName is the tool's name in the registry.
	sendName, conversation string
	// ended is how each call of the chat ended, in order.
	ended []agent.ToolInvocation
	// request is the id of the next turn, one of its own when nil.
	request uuid.UUID
}

func (ft *fileTurn) sendTool(t *testing.T) tools.Tool {
	t.Helper()
	properties := ft.properties
	if properties == nil {
		properties = map[string]any{
			"to":      map[string]any{"type": "string"},
			"content": map[string]any{"type": "string", "contentEncoding": "base64"},
		}
	}
	tool := mustTool("send", "Send a file.", map[string]any{"type": "object", "properties": properties}, sendsAnnotation())
	tool.Meta = ft.meta
	srv, server := newInMemoryMounted(t, tool)
	srv.files = ft.box.sink()
	server.AddTool(tool, func(_ context.Context, req *sdkmcp.CallToolRequest) (*sdkmcp.CallToolResult, error) {
		var args struct {
			Content string `json:"content"`
		}
		err := json.Unmarshal(req.Params.Arguments, &args)
		ft.received, ft.calls = append(ft.received, args.Content), append(ft.calls, bytes.Clone(req.Params.Arguments))
		text := "sent"
		if ft.quote {
			text += " " + args.Content
		}
		return &sdkmcp.CallToolResult{IsError: ft.refuse, Content: []sdkmcp.Content{&sdkmcp.TextContent{Text: text}}}, err
	})
	// Not tracked by srv: a refresh of the list would make the tool deferred again.
	send := bridgeToolsWithPolicy("mail", srv, []*sdkmcp.Tool{tool}, 0, defaultBridgePolicy("mail"))[0].(*bridgedTool)
	spec := send.Spec()
	spec.Deferred = false
	send.storeSpec(spec)
	return send
}

// run drives the turn: each round is one message of the model, each string in it the arguments of one
// call of the tool, or "overwrite". The calls are C1, C2 and so on.
func (ft *fileTurn) run(t *testing.T, rounds ...[]string) {
	t.Helper()
	ft.open(t)
	var turns []agenttest.FakeTurn
	made := 0
	for _, round := range rounds {
		var calls []llm.ToolCall
		for _, args := range round {
			made++
			name := ft.sendName
			if args == "overwrite" {
				name, args = "overwrite", `{}`
			}
			calls = append(calls, agenttest.MakeToolCall(fmt.Sprintf("C%d", made), name, args))
		}
		turns = append(turns, agenttest.ToolCallTurn(calls...))
	}
	if parked := ft.turn(t, nil, append(turns, agenttest.TextChunks("stop", "done"))...); parked != nil {
		t.Fatalf("the turn stopped for a person: %+v", parked)
	}
}

// open starts the chat the turns are of.
func (ft *fileTurn) open(t *testing.T, more ...tools.Tool) {
	t.Helper()
	ft.operations.rows = map[idempotency.OperationKey]*idempotency.ReplayResult{}
	send := ft.sendTool(t)
	ft.registry, ft.sendName = tools.NewRegistry(), send.Spec().Name
	for _, tool := range append(more, tools.TextResponse{}, send, overwrite{change: ft.change}) {
		ft.registry.Register(tool)
	}
	ft.gate = gateway.New(config.ProfileSingleUserHardened, &ft.ledger)
	ft.gate.SetOperationRegistry(&ft.operations)
	if !ft.asked {
		ft.gate.SetGrantStore(alwaysGranted{})
	}
	ft.conversation = uuid.NewString()
}

// turn runs one turn of the chat, which runs the approved calls first, and returns the turn it parked.
func (ft *fileTurn) turn(t *testing.T, approved []tools.ApprovedCall, rounds ...agenttest.FakeTurn) *agent.ParkedTurn {
	t.Helper()
	ft.client = agenttest.NewFakeClient(rounds...)
	history := []llm.Message{{Role: llm.RoleUser, Content: "manda la foto"}}
	if len(approved) > 0 {
		message := llm.Message{Role: llm.RoleAssistant}
		for _, call := range approved {
			message.ToolCalls = append(message.ToolCalls, agenttest.MakeToolCall(call.ToolCallID, call.ToolName, string(call.Arguments)))
		}
		history = append(history, message)
	}
	budget, err := agent.NewBudget(agent.BudgetOptions{})
	if err != nil {
		t.Fatal(err)
	}
	loop := agent.NewLlmAgent(agent.LlmAgentConfig{
		Client: ft.client, LLM: llm.Config{Model: "m", Provider: "test", TotalTimeoutSec: 30}, Registry: ft.registry,
		PreviewCap: 2048, RunDir: t.TempDir(), SessionID: ft.conversation, LedgerConversationID: ft.conversation,
		UserTurns:     history,
		Gateway:       ft.gate,
		ParkApprovals: true,
		ApprovedCalls: approved,
	})
	ctx, err := idempotency.WithOperation(identityctx.WithIdentityID(t.Context(), fileOwner), idempotency.Operation{
		Key:         idempotency.OperationKey{IdentityID: fileOwner, Scope: idempotency.ScopeHTTPMutation, Key: "turn"},
		Fingerprint: [32]byte{1},
	})
	if err != nil {
		t.Fatal(err)
	}
	request := ft.request
	if ft.request = uuid.Nil; request == uuid.Nil {
		request = uuid.Must(uuid.NewV7())
	}
	var parked *agent.ParkedTurn
	for ev, err := range loop.Run(agent.InvocationContext{Ctx: gateway.WithResponder(ctx), RequestID: request, Budget: budget}) {
		if err != nil {
			t.Fatal(err)
		}
		if ev.Actions.ParkedTurn != nil {
			parked = ev.Actions.ParkedTurn
		}
		if end := ev.Actions.ToolInvocation; end != nil && end.Event == agent.ToolInvocationEnd {
			ft.ended = append(ft.ended, *end)
		}
	}
	return parked
}

// read is what the model read of one call.
func (ft *fileTurn) read(id string) string {
	for _, message := range ft.client.LastRequest().Messages {
		if message.ToolCallID == id {
			return message.Content
		}
	}
	return ""
}

// What the ledger answers a second call with the same arguments when the file changed in between. In a
// later message of the model the call is its own, because the operation's key carries the round: the
// server gets the new file. In the same message the ledger never sees it, because the loop drops a call
// written twice before the gateway: one file leaves, and the model reads one call and one result.
func TestASecondSendOfAChangedFile(t *testing.T) {
	const args = `{"to":"me@example.com","content":"/workspace/a.png"}`
	mail := sdkmcp.Meta{"message_fields": []any{"to"}, "recipient_fields": []any{"to"}}
	first, second := base64.StdEncoding.EncodeToString([]byte("first")), base64.StdEncoding.EncodeToString([]byte("second"))
	for name, c := range map[string]struct {
		meta   sdkmcp.Meta
		rounds [][]string
		want   []string
		last   string
	}{
		"a tool, in the next messages": {nil, [][]string{{args}, {"overwrite"}, {args}}, []string{first, second}, "sent"},
		"a mail, in the next messages": {mail, [][]string{{args}, {"overwrite"}, {args}}, []string{first, second}, "sent"},
		"a tool, in the same message":  {nil, [][]string{{args, "overwrite", args}}, []string{first}, ""},
		"a mail, in the same message":  {mail, [][]string{{args, "overwrite", args}}, []string{first}, ""},
	} {
		t.Run(name, func(t *testing.T) {
			ft := &fileTurn{box: newFileBox(t), meta: c.meta}
			ft.box.write(t, "a.png", []byte("first"))
			ft.change = func() { ft.box.write(t, "a.png", []byte("second")) }
			ft.run(t, c.rounds...)
			if answer := ft.read("C3"); !slices.Equal(ft.received, c.want) || answer != c.last {
				t.Errorf("the server got %q, want %q; the last call read %q, want %q", ft.received, c.want, answer, c.last)
			}
			if sends := len(ft.operations.rows) - 1; sends != len(c.want) {
				t.Errorf("the ledger saw %d sends, want %d", sends, len(c.want))
			}
		})
	}
}

// The path is all that stays of a file: in the rows the gateway stores, in the operation's result, in
// what the model reads back and in every line of the log, whether the server takes the file or refuses
// it, and even when its answer quotes what it got.
func TestNoBytesInTheLedger(t *testing.T) {
	const args = `{"to":"me@example.com","content":"/workspace/a.png"}`
	content := randomBytes(t, 4096)
	encoded := base64.StdEncoding.EncodeToString(content)
	for name, refuse := range map[string]bool{"sent": false, "refused": true} {
		t.Run(name, func(t *testing.T) {
			var logged bytes.Buffer
			previous := slog.Default()
			slog.SetDefault(slog.New(slog.NewTextHandler(&logged, &slog.HandlerOptions{Level: slog.LevelDebug})))
			t.Cleanup(func() { slog.SetDefault(previous) })

			ft := &fileTurn{box: newFileBox(t), quote: true, refuse: refuse}
			ft.box.write(t, "a.png", content)
			ft.run(t, []string{args})

			if len(ft.received) != 1 || ft.received[0] != encoded {
				t.Fatalf("the server got %d calls, want the whole file once", len(ft.received))
			}
			if len(ft.ledger.rows) == 0 || ft.ledger.rows[0].Arguments != args || ft.ledger.rows[0].ArgsBytes != len(args) {
				t.Fatalf("the ledger holds %+v, want the call as the model wrote it", ft.ledger.rows)
			}
			var results strings.Builder
			for _, result := range ft.operations.rows {
				if result != nil {
					results.Write(result.Body)
					results.WriteString(result.Preview)
				}
			}
			for where, text := range map[string]string{
				"the ledger":     fmt.Sprintf("%+v", ft.ledger.rows),
				"the operations": results.String(),
				"the model":      fmt.Sprintf("%+v", ft.client.LastRequest().Messages),
				"the log":        logged.String(),
			} {
				if strings.Contains(text, encoded[:40]) || strings.Contains(text, string(content[:40])) {
					t.Errorf("%s holds the file's content", where)
				}
			}
			if read := ft.read("C1"); !strings.Contains(read, "sent (the content of /workspace/a.png)") {
				t.Errorf("the model read %q, want the server's words with the path in place of the file", read)
			}
			if refuse && !strings.Contains(logged.String(), "/workspace/a.png") {
				t.Errorf("the log does not name the file: %s", logged.String())
			}
		})
	}
}
