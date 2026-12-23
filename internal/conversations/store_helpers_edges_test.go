package conversations

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"testing"

	"github.com/chetto1983/aura/internal/llm"
)

func TestMaybeSpillReportsTheFailingSidecarLeg(t *testing.T) {
	t.Parallel()
	body := strings.Repeat("x", 32)

	t.Run("traversal-shaped conversation id never reaches the filesystem", func(t *testing.T) {
		t.Parallel()
		s := newFakeStore(&Store{runDir: t.TempDir(), turnCapBytes: 8})
		if _, _, err := s.maybeSpill("../escape", 1, body); err == nil {
			t.Fatal("maybeSpill accepted a traversal-shaped conversation id")
		}
	})

	t.Run("unwritable sidecar directory names the path", func(t *testing.T) {
		t.Parallel()
		runDir := t.TempDir()
		// The per-conversation directory cannot be created because a regular file
		// already occupies the path MkdirAll needs.
		blocker := filepath.Join(runDir, "conversations")
		if err := os.WriteFile(blocker, []byte("not a directory"), 0o600); err != nil {
			t.Fatalf("seed blocker: %v", err)
		}
		s := newFakeStore(&Store{runDir: runDir, turnCapBytes: 8})
		_, _, err := s.maybeSpill("c1", 3, body)
		if err == nil {
			t.Fatal("maybeSpill succeeded with an unwritable sidecar directory")
		}
		if !strings.Contains(err.Error(), "write turn sidecar") {
			t.Fatalf("error does not name the failing leg: %v", err)
		}
	})
}

func TestOptionalInt8MapsZeroToNull(t *testing.T) {
	t.Parallel()
	if got := optionalInt8(0); got.Valid {
		t.Fatalf("optionalInt8(0) = %+v, want NULL", got)
	}
	got := optionalInt8(42)
	if !got.Valid || got.Int64 != 42 {
		t.Fatalf("optionalInt8(42) = %+v, want 42", got)
	}
}

func TestRepairManagedToolMessagePairsWithEmptyInput(t *testing.T) {
	t.Parallel()
	if got := repairManagedToolMessagePairs(nil); got != nil {
		t.Fatalf("repair(nil) = %+v, want nil", got)
	}
}

func TestRepairDropsAnAssistantWhoseToolCallIDsAreUnusable(t *testing.T) {
	t.Parallel()
	// An assistant turn whose tool_call IDs are empty or duplicated cannot be paired
	// with its results, so the whole group is dropped rather than emitted as orphans.
	for name, calls := range map[string][]llm.ToolCall{
		"empty id":     {{ID: ""}},
		"duplicate id": {{ID: "dup"}, {ID: "dup"}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			in := []llm.Message{
				{Role: llm.RoleUser, Content: "ask"},
				{Role: llm.RoleAssistant, ToolCalls: calls},
				{Role: llm.RoleTool, ToolCallID: "dup", Content: "result"},
				{Role: llm.RoleUser, Content: "next"},
			}
			got := repairManagedToolMessagePairs(in)
			if len(got) != 2 || got[0].Content != "ask" || got[1].Content != "next" {
				t.Fatalf("repair kept the unusable group: %+v", got)
			}
		})
	}
}

func TestRepairKeepsCompactedPointersAsAssistantMemory(t *testing.T) {
	t.Parallel()
	pointer := "[" + evictedResultMarker + " see read_tool_output]"
	in := []llm.Message{
		{Role: llm.RoleAssistant, ToolCalls: []llm.ToolCall{{ID: ""}}},
		{Role: llm.RoleTool, ToolCallID: "t1", Content: pointer},
		{Role: llm.RoleTool, ToolCallID: "t2", Content: "ordinary result"},
	}
	got := repairManagedToolMessagePairs(in)
	if len(got) != 1 {
		t.Fatalf("repair returned %d messages, want only the preserved pointer: %+v", len(got), got)
	}
	if got[0].Role != llm.RoleAssistant || got[0].Content != pointer {
		t.Fatalf("pointer was not preserved as assistant memory: %+v", got[0])
	}
}

func TestRepairRecoversAMissingToolResult(t *testing.T) {
	t.Parallel()
	// The assistant's IDs are valid but the group is incomplete, so the recovery leg
	// synthesizes the absent result instead of emitting an unpaired tool call.
	in := []llm.Message{
		{Role: llm.RoleAssistant, ToolCalls: []llm.ToolCall{{ID: "a"}, {ID: "b"}}},
		{Role: llm.RoleTool, ToolCallID: "a", Content: "real result"},
	}
	got := repairManagedToolMessagePairs(in)
	if len(got) != 3 {
		t.Fatalf("repair returned %d messages, want assistant + 2 results: %+v", len(got), got)
	}
	if got[2].ToolCallID != "b" || !strings.Contains(got[2].Content, "crash recovery") {
		t.Fatalf("missing result was not recovered: %+v", got[2])
	}
}

func TestRecoveryToolResultContentNamesAnUnnamedTool(t *testing.T) {
	t.Parallel()
	got := RecoveryToolResultContent(llm.ToolCall{})
	if !strings.Contains(got, `tool "unknown"`) {
		t.Fatalf("recovery content = %q, want the unknown-tool placeholder", got)
	}
}

func TestToolCallHasIDRejectsEmptyAndAbsentIDs(t *testing.T) {
	t.Parallel()
	calls := []llm.ToolCall{{ID: "a"}}
	if toolCallHasID(calls, "") {
		t.Fatal("an empty tool_call_id matched")
	}
	if toolCallHasID(calls, "b") {
		t.Fatal("an absent tool_call_id matched")
	}
	if !toolCallHasID(calls, "a") {
		t.Fatal("a present tool_call_id did not match")
	}
}

func TestValidToolResultGroupRejectsATruncatedGroup(t *testing.T) {
	t.Parallel()
	// Two calls but only one message left after the assistant: the group cannot be
	// complete, and the check must say so before it indexes past the slice.
	in := []llm.Message{
		{Role: llm.RoleAssistant, ToolCalls: []llm.ToolCall{{ID: "a"}, {ID: "b"}}},
		{Role: llm.RoleTool, ToolCallID: "a"},
	}
	if validToolResultGroup(in, 0) {
		t.Fatal("a truncated tool-result group was accepted")
	}

	// The right number of messages follow, but one is not a tool result.
	interleaved := []llm.Message{
		{Role: llm.RoleAssistant, ToolCalls: []llm.ToolCall{{ID: "a"}}},
		{Role: llm.RoleUser, Content: "interrupted"},
		{Role: llm.RoleTool, ToolCallID: "a"},
	}
	if validToolResultGroup(interleaved, 0) {
		t.Fatal("a non-tool message was accepted as a tool result")
	}

	// A result answers an id the assistant never called.
	foreign := []llm.Message{
		{Role: llm.RoleAssistant, ToolCalls: []llm.ToolCall{{ID: "a"}}},
		{Role: llm.RoleTool, ToolCallID: "b"},
		{Role: llm.RoleUser, Content: "next"},
	}
	if validToolResultGroup(foreign, 0) {
		t.Fatal("a foreign tool_call_id was accepted")
	}
}

func TestReadTurnSidecarReservedFailsClosed(t *testing.T) {
	t.Parallel()

	t.Run("missing run root", func(t *testing.T) {
		t.Parallel()
		s := newFakeStore(&Store{runDir: filepath.Join(t.TempDir(), "absent"), turnCapBytes: 8})
		if _, err := s.readTurnSidecar("c1", 1); err == nil {
			t.Fatal("read succeeded against a missing run root")
		}
	})

	t.Run("sidecar path is a directory", func(t *testing.T) {
		t.Parallel()
		runDir := t.TempDir()
		if err := os.MkdirAll(filepath.Join(runDir, "conversations", "c1", "1.content"), 0o750); err != nil {
			t.Fatalf("seed directory: %v", err)
		}
		s := newFakeStore(&Store{runDir: runDir, turnCapBytes: 8})
		_, err := s.readTurnSidecar("c1", 1)
		if err == nil || !strings.Contains(err.Error(), "is a directory") {
			t.Fatalf("read a directory as a sidecar: %v", err)
		}
	})

	t.Run("declared size over the cap", func(t *testing.T) {
		t.Parallel()
		s := seededSidecarStore(t, "c1", 1, "0123456789")
		_, err := s.readTurnSidecarReserved("c1", 1, 4, nil)
		if err == nil || !strings.Contains(err.Error(), "limit 4") {
			t.Fatalf("oversized sidecar was accepted: %v", err)
		}
	})

	t.Run("reservation refused", func(t *testing.T) {
		t.Parallel()
		s := seededSidecarStore(t, "c1", 1, "0123456789")
		refused := errors.New("budget exhausted")
		_, err := s.readTurnSidecarReserved("c1", 1, 64, func(int64) error { return refused })
		if !errors.Is(err, refused) {
			t.Fatalf("reservation error was swallowed: %v", err)
		}
	})

	t.Run("capped read returns the whole turn", func(t *testing.T) {
		t.Parallel()
		s := seededSidecarStore(t, "c1", 2, "payload")
		var reserved int64
		got, err := s.readTurnSidecarReserved("c1", 2, 64, func(n int64) error { reserved = n; return nil })
		if err != nil {
			t.Fatalf("capped read failed: %v", err)
		}
		if string(got) != "payload" || reserved != int64(len("payload")) {
			t.Fatalf("capped read = %q reserved=%d, want the whole turn", got, reserved)
		}
	})
}

func seededSidecarStore(t *testing.T, conversationID string, seq int, body string) *Store {
	t.Helper()
	runDir := t.TempDir()
	dir := filepath.Join(runDir, "conversations", conversationID)
	if err := os.MkdirAll(dir, 0o750); err != nil {
		t.Fatalf("seed sidecar dir: %v", err)
	}
	name := filepath.Join(dir, strconv.Itoa(seq)+".content")
	if err := os.WriteFile(name, []byte(body), 0o600); err != nil {
		t.Fatalf("seed sidecar: %v", err)
	}
	return newFakeStore(&Store{runDir: runDir, turnCapBytes: 8})
}

// recordBetweenCallAndResult is the shape the lab VM stored on 2026-11-28 (conversation
// 01a221cc…, turns #129–#131): a scheduled run's record appended out of band while the turn
// was waiting for its own shell_exec result.
func recordBetweenCallAndResult() []llm.Message {
	call := llm.ToolCall{ID: "call-1", Type: "function"}
	call.Function.Name = "shell_exec"
	return []llm.Message{
		{Role: llm.RoleAssistant, ToolCalls: []llm.ToolCall{call}},
		{Role: llm.RoleAssistant, Content: "[Scheduled task report — agent_job 01a221d9]\nNessuna anomalia"},
		{Role: llm.RoleTool, ToolCallID: "call-1", Content: "waited"},
	}
}

func TestRepairMovesRecordAfterItsToolResult(t *testing.T) {
	t.Parallel()
	in := recordBetweenCallAndResult()
	got := repairManagedToolMessagePairs(in)
	want := []llm.Message{in[0], in[2], in[1]}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("repair = %+v\nwant the call, its real result, then the record: %+v", got, want)
	}
}

func TestRepairMovesTwoRecordsAndKeepsTheirOrder(t *testing.T) {
	t.Parallel()
	in := []llm.Message{
		{Role: llm.RoleAssistant, ToolCalls: []llm.ToolCall{{ID: "a"}, {ID: "b"}}},
		{Role: llm.RoleAssistant, Content: "record A"},
		{Role: llm.RoleAssistant, Content: "record B"},
		{Role: llm.RoleTool, ToolCallID: "a", Content: "result a"},
		{Role: llm.RoleTool, ToolCallID: "b", Content: "result b"},
	}
	got := repairManagedToolMessagePairs(in)
	want := []llm.Message{in[0], in[3], in[4], in[1], in[2]}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("repair = %+v\nwant %+v", got, want)
	}
}

func TestRepairWithMissingResultRecoversThatCallAlone(t *testing.T) {
	t.Parallel()
	in := []llm.Message{
		{Role: llm.RoleAssistant, ToolCalls: []llm.ToolCall{{ID: "a"}, {ID: "b"}}},
		{Role: llm.RoleAssistant, Content: "record A"},
		{Role: llm.RoleTool, ToolCallID: "a", Content: "result a"},
	}
	got := repairManagedToolMessagePairs(in)
	if len(got) != 4 || got[1].Content != "result a" || got[2].ToolCallID != "b" ||
		!strings.Contains(got[2].Content, "crash recovery") || got[3].Content != "record A" {
		t.Fatalf("repair = %+v, want a's real result, a stand-in for b alone, then the record", got)
	}
}

func TestRepairDisplayShowsTheRealResultBehindARecord(t *testing.T) {
	t.Parallel()
	msgs := recordBetweenCallAndResult()
	in := make([]DisplayTurn, len(msgs))
	for i, m := range msgs {
		in[i] = DisplayTurn{Seq: 129 + i, ParentSeq: 128 + i, Message: m}
	}
	shown := DisplayMessages(repairDisplayTurns(in))
	if len(shown) != 3 || shown[1].Content != "waited" {
		t.Fatalf("display = %+v, want the real result second", shown)
	}
}

// TestRepairMovesARecordBetweenParallelResults: each result of a parallel batch is its own
// AppendTurn, so a record can land between two of them.
func TestRepairMovesARecordBetweenParallelResults(t *testing.T) {
	t.Parallel()
	in := []llm.Message{
		{Role: llm.RoleAssistant, ToolCalls: []llm.ToolCall{{ID: "a"}, {ID: "b"}}},
		{Role: llm.RoleTool, ToolCallID: "a", Content: "result a"},
		{Role: llm.RoleAssistant, Content: "record"},
		{Role: llm.RoleTool, ToolCallID: "b", Content: "result b"},
	}
	got := repairManagedToolMessagePairs(in)
	want := []llm.Message{in[0], in[1], in[3], in[2]}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("repair = %+v\nwant both real results, then the record: %+v", got, want)
	}
}

// TestRepairDisplayKeepsTheChainLinear: the history snapshot hangs each turn from ParentSeq, so a
// moved turn must keep the thread one chain, not open a branch the operator never made.
func TestRepairDisplayKeepsTheChainLinear(t *testing.T) {
	t.Parallel()
	msgs := append(recordBetweenCallAndResult(), llm.Message{Role: llm.RoleAssistant, Content: "reply"})
	in := make([]DisplayTurn, len(msgs))
	for i, m := range msgs {
		in[i] = DisplayTurn{Seq: 129 + i, ParentSeq: 128 + i, Message: m}
	}
	got := repairDisplayTurns(in)
	for i, turn := range got {
		if want := 128 + i; turn.ParentSeq != want || turn.Seq != want+1 {
			t.Fatalf("turn %d = seq %d parent %d, want a linear chain seq %d parent %d: %+v", i, turn.Seq, turn.ParentSeq, want+1, want, got)
		}
	}
	if got[1].Message.Content != "waited" || got[2].Message.Content != in[1].Message.Content {
		t.Fatalf("display = %+v, want the real result under the call, then the record", DisplayMessages(got))
	}
}
