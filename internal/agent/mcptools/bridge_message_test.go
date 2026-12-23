package mcptools

import (
	"bytes"
	"encoding/json"
	"log/slog"
	"reflect"
	"strings"
	"testing"

	sdkmcp "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/chetto1983/aura/internal/agent/tools"
)

// messageTool is a tool whose _meta holds the JSON object raw, as a real server's tools/list
// decodes to.
func messageTool(t *testing.T, ann *sdkmcp.ToolAnnotations, raw string) *sdkmcp.Tool {
	t.Helper()
	tool := mustTool("send_message", "Send.", nil, ann)
	if err := json.Unmarshal([]byte(raw), &tool.Meta); err != nil {
		t.Fatal(err)
	}
	return tool
}

type declaredMessage struct {
	message        bool
	fields, unless []string
}

func messageOf(spec tools.Spec) declaredMessage {
	return declaredMessage{spec.DeclaresMessage, spec.MessageFields, spec.MessageUnless}
}

func TestBridgeCopiesTheDeclaredMessage(t *testing.T) {
	for raw, want := range map[string]declaredMessage{
		`{"message_fields":["subject","body"]}`:                                {true, []string{"subject", "body"}, nil},
		`{"message_fields":["body"],"message_unless":["draft_only"]}`:          {true, []string{"body"}, []string{"draft_only"}},
		`{"message_fields":[]}`:                                                {true, []string{}, nil},
		`{"message_fields":["body"],"message_unless":[]}`:                      {true, []string{"body"}, []string{}},
		`{"recipient_fields":["to"],"message_fields":["body"],"unrelated":42}`: {true, []string{"body"}, nil},
	} {
		if got := messageOf(bridgeOne(t, messageTool(t, sendsAnnotation(), raw))); !reflect.DeepEqual(got, want) {
			t.Errorf("%s: %#v, want %#v", raw, got, want)
		}
	}
}

// A malformed declaration declares nothing, all or nothing, and moves no tier: the card then keeps
// the words every other call has, which are never wrong. A malformed message_unless takes the
// declaration with it, since "Send" on a call that only saves a draft would be false.
func TestBridgeIgnoresAMalformedMessage(t *testing.T) {
	for _, raw := range []string{
		`{}`,
		`{"message_fields":"body"}`,
		`{"message_fields":[1]}`,
		`{"message_fields":[""]}`,
		`{"message_fields":["body","  "]}`,
		`{"message_fields":["body",null]}`,
		`{"message_fields":{}}`,
		`{"message_fields":null}`,
		`{"message_fields":true}`,
		`{"message_unless":["draft_only"]}`,
		`{"message_fields":["body"],"message_unless":"draft_only"}`,
		`{"message_fields":["body"],"message_unless":[true]}`,
		`{"message_fields":["body"],"message_unless":null}`,
	} {
		spec := bridgeOne(t, messageTool(t, sendsAnnotation(), raw))
		if got := messageOf(spec); !reflect.DeepEqual(got, declaredMessage{}) || !spec.Mutating || !spec.Destructive {
			t.Errorf("%s: %#v, mutating %v, destructive %v; want no message on a Destructive tool", raw, got, spec.Mutating, spec.Destructive)
		}
	}
}

// Only a Destructive tool's declaration is kept: a read or an ordinary write that says it is a
// message gains no card and no words.
func TestDeclaredMessageDoesNotRaiseTier(t *testing.T) {
	raw := `{"message_fields":["body"],"message_unless":["draft_only"]}`
	write := &sdkmcp.ToolAnnotations{DestructiveHint: new(bool), IdempotentHint: true}
	for name, ann := range map[string]*sdkmcp.ToolAnnotations{"read": {ReadOnlyHint: true}, "write": write} {
		spec := bridgeOne(t, messageTool(t, ann, raw))
		if spec.Destructive || !reflect.DeepEqual(messageOf(spec), declaredMessage{}) {
			t.Errorf("a %s that declares a message: destructive %v, %#v", name, spec.Destructive, messageOf(spec))
		}
	}
}

// A reconnect reads the declaration again and reports each change, an empty list gained or lost
// included.
func TestBridgeRefreshesTheMessage(t *testing.T) {
	var logs bytes.Buffer
	old := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&logs, &slog.HandlerOptions{Level: slog.LevelWarn})))
	t.Cleanup(func() { slog.SetDefault(old) })

	bt := bridgeTools("mail", nil, []*sdkmcp.Tool{mustTool("send_message", "Send.", nil, sendsAnnotation())}, defaultMCPCallTimeout)[0].(*bridgedTool)
	changes := 0
	for i, tc := range []struct {
		raw     string
		want    declaredMessage
		changed bool
	}{
		{`{"message_fields":[]}`, declaredMessage{true, []string{}, nil}, true},
		{`{"message_fields":["body"]}`, declaredMessage{true, []string{"body"}, nil}, true},
		{`{"message_fields":["body"]}`, declaredMessage{true, []string{"body"}, nil}, false},
		{`{"message_fields":["body"],"message_unless":["draft_only"]}`, declaredMessage{true, []string{"body"}, []string{"draft_only"}}, true},
		{`{}`, declaredMessage{}, true},
	} {
		bt.refreshSpec(messageTool(t, sendsAnnotation(), tc.raw))
		if got := messageOf(bt.Spec()); !reflect.DeepEqual(got, tc.want) {
			t.Fatalf("reconnect %d: %#v, want %#v", i, got, tc.want)
		}
		if tc.changed {
			changes++
		}
		if n := strings.Count(logs.String(), "message declaration changed on reconnect"); n != changes {
			t.Fatalf("reconnect %d: %d warnings, want %d: %s", i, n, changes, logs.String())
		}
	}
}
