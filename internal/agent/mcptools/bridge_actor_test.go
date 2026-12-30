package mcptools

import (
	"context"
	"strings"
	"testing"

	"github.com/chetto1983/aura/internal/activesources"
	"github.com/chetto1983/aura/internal/agent/tools"
	"github.com/chetto1983/aura/internal/mcp"
)

// TestActorFromContextDistinguishesParentAndWorker pins the D-10 signal:
// a delegated (worker) dispatch reads role=worker, everything else reads
// role=parent, and RunID is whatever tools.WithRequestID stamped -- never
// invented here.
func TestActorFromContextDistinguishesParentAndWorker(t *testing.T) {
	t.Run("no request id, no delegation marker", func(t *testing.T) {
		got := actorFromContext(context.Background())
		if got.Role != actorRoleParent || got.RunID != "" {
			t.Fatalf("actor = %+v, want {Role:parent, RunID:\"\"}", got)
		}
	})
	t.Run("parent turn", func(t *testing.T) {
		ctx := tools.WithRequestID(context.Background(), "run-parent-1")
		got := actorFromContext(ctx)
		if got.Role != actorRoleParent || got.RunID != "run-parent-1" {
			t.Fatalf("actor = %+v, want {Role:parent, RunID:run-parent-1}", got)
		}
	})
	t.Run("worker dispatch", func(t *testing.T) {
		ctx := tools.WithRequestID(context.Background(), "run-worker-1")
		ctx = tools.WithDelegatedDispatch(ctx)
		got := actorFromContext(ctx)
		if got.Role != actorRoleWorker || got.RunID != "run-worker-1" {
			t.Fatalf("actor = %+v, want {Role:worker, RunID:run-worker-1}", got)
		}
	})
}

// TestActorSessionKeyOnlyDivergesForWorkers pins the scope of the session-pool
// key extension: the operator's own turns keep sharing one session (identical
// key to pre-D-10 behavior); only a worker with a real run id gets a distinct,
// per-run bucket.
func TestActorSessionKeyOnlyDivergesForWorkers(t *testing.T) {
	cases := []struct {
		name  string
		actor mcpActor
		want  string
	}{
		{"parent, no run id", mcpActor{Role: actorRoleParent}, "identity-1"},
		{"parent, with run id", mcpActor{Role: actorRoleParent, RunID: "run-1"}, "identity-1"},
		{"worker, no run id yet", mcpActor{Role: actorRoleWorker}, "identity-1"},
		{"worker, with run id", mcpActor{Role: actorRoleWorker, RunID: "run-w1"}, "identity-1|actor|run-w1"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := actorSessionKey("identity-1", tc.actor); got != tc.want {
				t.Errorf("actorSessionKey = %q, want %q", got, tc.want)
			}
		})
	}
	t.Run("two distinct workers never collide", func(t *testing.T) {
		a := actorSessionKey("identity-1", mcpActor{Role: actorRoleWorker, RunID: "run-w1"})
		b := actorSessionKey("identity-1", mcpActor{Role: actorRoleWorker, RunID: "run-w2"})
		if a == b {
			t.Fatalf("two distinct worker runs collided on key %q", a)
		}
	})
}

// TestActorHeaderFuncNilWhenNoRunID proves a ctx with no derivable run id (no
// turn active) adds no header at all, rather than a header with an empty
// value -- an empty-but-present header is what a naive "always set" version
// would produce and is indistinguishable from a real empty actor on the wire.
func TestActorHeaderFuncNilWhenNoRunID(t *testing.T) {
	if got := ActorHeaderFunc(context.Background()); got != nil {
		t.Fatalf("ActorHeaderFunc = %v, want nil", got)
	}
}

// TestActorHeaderFuncCarriesRoleAndRunID pins the exact header names
// cmd/arcadedb-mcp reads (bridge_actor.go's actorRunIDHeader/actorRoleHeader).
func TestActorHeaderFuncCarriesRoleAndRunID(t *testing.T) {
	ctx := tools.WithRequestID(context.Background(), "run-w9")
	ctx = tools.WithDelegatedDispatch(ctx)
	got := ActorHeaderFunc(ctx)
	if got["X-Aura-Actor-Run-Id"] != "run-w9" {
		t.Errorf("run id header = %q, want run-w9", got["X-Aura-Actor-Run-Id"])
	}
	if got["X-Aura-Actor-Role"] != "worker" {
		t.Errorf("role header = %q, want worker", got["X-Aura-Actor-Role"])
	}
}

// decodeRecallSources reads a header value back through the decoder cmd/arcadedb-mcp uses,
// which accepts only the canonical encoding of its own sources.
func decodeRecallSources(t *testing.T, header string) []activesources.Source {
	t.Helper()
	sources, err := activesources.Decode(header)
	if err != nil {
		t.Fatalf("active-source header %q does not decode: %v", header, err)
	}
	return sources
}

func TestRecallContextHeaders(t *testing.T) {
	ctx := tools.WithRequestID(context.Background(), "turn-a")
	ctx = tools.WithToolCallContext(ctx, "conversation-a", "call-a", t.TempDir(), 2048)
	ctx = tools.WithDelegatedDispatch(ctx)
	headersA := memoryHeaderFunc(ctx)
	if headersA[actorRunIDHeader] != "turn-a" || headersA[actorRoleHeader] != actorRoleWorker {
		t.Fatalf("actor headers were not preserved: %v", headersA)
	}
	valueA := headersA[activesources.Header]
	if valueA == "" {
		t.Fatal("active-source header is absent")
	}
	sourcesA := decodeRecallSources(t, valueA)
	if len(sourcesA) != 1 || sourcesA[0] != (activesources.Source{ConversationID: "conversation-a", TurnID: "turn-a"}) {
		t.Fatalf("first active sources = %+v", sourcesA)
	}

	ctx = tools.WithRequestID(context.Background(), "turn-b")
	ctx = tools.WithToolCallContext(ctx, "conversation-b", "call-b", t.TempDir(), 2048)
	headersB := memoryHeaderFunc(ctx)
	valueB := headersB[activesources.Header]
	if valueB == "" || valueB == valueA {
		t.Fatalf("reused-session headers are stale: first=%q second=%q", valueA, valueB)
	}
	sourcesB := decodeRecallSources(t, valueB)
	if len(sourcesB) != 1 || sourcesB[0] != (activesources.Source{ConversationID: "conversation-b", TurnID: "turn-b"}) {
		t.Fatalf("second active sources = %+v", sourcesB)
	}

	if got := memoryHeaderFunc(context.Background()); got != nil {
		t.Fatalf("bare context headers = %v, want nil", got)
	}

	over := tools.WithRequestID(context.Background(), "turn-over-cap")
	over = tools.WithToolCallContext(over, strings.Repeat("c", 4096), "call-over", t.TempDir(), 2048)
	if got := memoryHeaderFunc(over)[activesources.Header]; got != "" {
		t.Fatalf("an over-cap conversation id produced an active-source header %q, want none", got)
	}
}

// The stretch travels beside the sources, never in them: a memory server older than it reads the
// sources as before.
func TestRecallContextCarriesWhatLeftThePrompt(t *testing.T) {
	call := func(ctx context.Context) map[string]string {
		ctx = tools.WithRequestID(ctx, "turn-a")
		return memoryHeaderFunc(tools.WithToolCallContext(ctx, "conversation-a", "call-a", t.TempDir(), 2048))
	}
	plain := call(context.Background())
	if _, sent := plain[activesources.ReadableHeader]; sent {
		t.Fatalf("a run that does not know what left its prompt says %v", plain)
	}
	stretch := activesources.Readable{After: 3, Before: 9}
	got := call(activesources.WithReadable(context.Background(), "conversation-a", stretch))
	if activesources.DecodeReadable(got[activesources.ReadableHeader]) != stretch {
		t.Fatalf("headers = %v, want the stretch %+v", got, stretch)
	}
	if got[activesources.Header] != plain[activesources.Header] {
		t.Fatalf("the stretch changed the sources: %q, was %q", got[activesources.Header], plain[activesources.Header])
	}
	for name, ctx := range map[string]context.Context{
		"nothing left it":      activesources.WithReadable(context.Background(), "conversation-a", activesources.Readable{After: 3}),
		"another conversation": activesources.WithReadable(context.Background(), "conversation-parent", stretch),
	} {
		if _, sent := call(ctx)[activesources.ReadableHeader]; sent {
			t.Errorf("%s: a stretch was sent", name)
		}
	}
}

func TestRecallContextHeadersProductionMount(t *testing.T) {
	options := mcp.SessionOptions{}
	configureIdentityScopedHeaders(&options, bridgePolicy{identityScoped: true}, nil)
	if options.HeaderFunc == nil {
		t.Fatal("identity-scoped production mount has no HeaderFunc")
	}
	ctx := tools.WithRequestID(context.Background(), "turn-mount")
	ctx = tools.WithToolCallContext(ctx, "conversation-mount", "call-mount", t.TempDir(), 2048)
	headers := options.HeaderFunc(ctx)
	if headers[actorRunIDHeader] != "turn-mount" || headers[actorRoleHeader] != actorRoleParent {
		t.Fatalf("production actor headers = %v", headers)
	}
	if headers[activesources.Header] == "" {
		t.Fatalf("production active-source header is absent: %v", headers)
	}

	unscoped := mcp.SessionOptions{}
	configureIdentityScopedHeaders(&unscoped, bridgePolicy{}, nil)
	if unscoped.HeaderFunc != nil {
		t.Fatal("non-identity-scoped mount received memory headers")
	}
}
