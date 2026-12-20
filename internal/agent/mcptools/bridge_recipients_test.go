package mcptools

import (
	"bytes"
	"context"
	"encoding/json"
	"log/slog"
	"slices"
	"strings"
	"testing"

	sdkmcp "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/chetto1983/aura/internal/agent/tools"
)

// sendsAnnotation is Gofer's annotation on its sends: not destructive, open world, not
// idempotent, which the bridge grades Destructive (unsafeToRepeatBeyondAura).
func sendsAnnotation() *sdkmcp.ToolAnnotations {
	return &sdkmcp.ToolAnnotations{DestructiveHint: new(bool)}
}

// declaringTool is a tool whose _meta.recipient_fields is the JSON value raw: it crosses the
// in-memory wire, so the bridge sees what a real server's tools/list decodes to.
func declaringTool(t *testing.T, name string, ann *sdkmcp.ToolAnnotations, raw string) *sdkmcp.Tool {
	t.Helper()
	var value any
	if err := json.Unmarshal([]byte(raw), &value); err != nil {
		t.Fatal(err)
	}
	tool := mustTool(name, "Send.", nil, ann)
	tool.Meta = sdkmcp.Meta{"recipient_fields": value}
	return tool
}

func bridgeOne(t *testing.T, tool *sdkmcp.Tool) tools.Spec {
	t.Helper()
	srv, _ := newInMemoryMounted(t, tool)
	got, err := bridgeDefault(context.Background(), "mail", srv)
	if err != nil {
		t.Fatalf("bridgeDefault: %v", err)
	}
	return got[0].Spec()
}

func TestBridgeCopiesDeclaredRecipientFields(t *testing.T) {
	spec := bridgeOne(t, declaringTool(t, "send_message", sendsAnnotation(), `["to","cc"]`))
	if !slices.Equal(spec.RecipientFields, []string{"to", "cc"}) || !spec.Destructive {
		t.Fatalf("spec = fields %v, destructive %v; want [to cc] on a Destructive tool", spec.RecipientFields, spec.Destructive)
	}
}

// A malformed declaration declares nothing, all or nothing, and leaves the tier where the
// annotations put it.
func TestBridgeIgnoresMalformedRecipientFields(t *testing.T) {
	for _, raw := range []string{`"to"`, `[1]`, `[""]`, `{}`, `["to",1]`, `[]`, `null`, `["to","  "]`} {
		spec := bridgeOne(t, declaringTool(t, "send_message", sendsAnnotation(), raw))
		if spec.RecipientFields != nil || !spec.Mutating || !spec.Destructive {
			t.Errorf("recipient_fields %s: fields %v, mutating %v, destructive %v; want nil fields on a Destructive tool",
				raw, spec.RecipientFields, spec.Mutating, spec.Destructive)
		}
	}
	if spec := bridgeOne(t, mustTool("send_message", "Send.", nil, sendsAnnotation())); spec.RecipientFields != nil || !spec.Destructive {
		t.Errorf("no _meta: fields %v, destructive %v", spec.RecipientFields, spec.Destructive)
	}
}

// Fields never make a tool outbound on their own: a read that declares them stays a read, and
// carries no fields a consent could bind.
func TestDeclaredFieldsDoNotRaiseTier(t *testing.T) {
	spec := bridgeOne(t, declaringTool(t, "list_messages", &sdkmcp.ToolAnnotations{ReadOnlyHint: true}, `["to"]`))
	if spec.Mutating || spec.Destructive || spec.RecipientFields != nil {
		t.Fatalf("a read with fields: mutating %v, destructive %v, fields %v; want a read with none",
			spec.Mutating, spec.Destructive, spec.RecipientFields)
	}
}

// A reconnect reads the declaration again, as it reads the tier: a restarted server's fields
// never go stale, and a change is reported next to the tier's.
func TestBridgeRefreshesRecipientFields(t *testing.T) {
	var logs bytes.Buffer
	old := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&logs, &slog.HandlerOptions{Level: slog.LevelWarn})))
	t.Cleanup(func() { slog.SetDefault(old) })
	changed := func() int { return strings.Count(logs.String(), "recipient fields changed on reconnect") }

	bt := bridgeTools("mail", nil, []*sdkmcp.Tool{mustTool("send_message", "Send.", nil, sendsAnnotation())}, defaultMCPCallTimeout)[0].(*bridgedTool)
	if fields := bt.Spec().RecipientFields; fields != nil {
		t.Fatalf("before the declaration: fields %v", fields)
	}
	for i, tc := range []struct {
		raw  string
		want []string
	}{
		{`["to","cc","bcc"]`, []string{"to", "cc", "bcc"}},
		{`["to","cc","bcc"]`, []string{"to", "cc", "bcc"}},
		{`["to"]`, []string{"to"}},
		{"", nil},
	} {
		tool := mustTool("send_message", "Send.", nil, sendsAnnotation())
		if tc.raw != "" {
			tool = declaringTool(t, "send_message", sendsAnnotation(), tc.raw)
		}
		bt.refreshSpec(tool)
		if fields := bt.Spec().RecipientFields; !slices.Equal(fields, tc.want) {
			t.Fatalf("reconnect %d: fields %v, want %v", i, fields, tc.want)
		}
	}
	if n := changed(); n != 3 {
		t.Fatalf("%d recipient-field warnings, want 3 (gained, changed, lost; none when unchanged): %s", n, logs.String())
	}
}

// The spec keeps the title the server declares, crossing the wire: Tool.Title first, else
// Annotations.Title; a tool with neither, or with nil annotations, has none.
func TestBridgeKeepsTheDeclaredTitle(t *testing.T) {
	titled := mustTool("send_message", "Send.", nil, &sdkmcp.ToolAnnotations{Title: "Annotated title"})
	titled.Title = "Invia un messaggio ✉"
	annotated := mustTool("send_message", "Send.", nil, &sdkmcp.ToolAnnotations{Title: "Send a message"})
	for _, c := range []struct {
		name string
		tool *sdkmcp.Tool
		want string
	}{
		{"Tool.Title wins", titled, "Invia un messaggio ✉"},
		{"Annotations.Title", annotated, "Send a message"},
		{"no annotations", mustTool("send_message", "Send.", nil, nil), ""},
		{"annotations without a title", mustTool("send_message", "Send.", nil, sendsAnnotation()), ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := bridgeOne(t, c.tool).Title; got != c.want {
				t.Errorf("Title = %q, want %q", got, c.want)
			}
		})
	}
}
