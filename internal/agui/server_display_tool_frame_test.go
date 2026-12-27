package agui

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"testing"

	"github.com/chetto1983/aura/internal/agent"
	"github.com/chetto1983/aura/internal/agent/display"
	"github.com/chetto1983/aura/internal/llm"
	"github.com/chetto1983/aura/internal/steer"
	"github.com/chetto1983/aura/internal/toolinvocations"
)

// A tool turn keeps what the model read, so an untrusted result is persisted inside its
// envelope. A person reads the result, and the cockpit's cards are derived from it.
func TestAFramedToolTurnShowsAndRederivesItsResult(t *testing.T) {
	t.Parallel()
	hist := webSearchTurn("c1", nil)
	// Literal & and <, as a real page has: json.Marshal would have hidden them as &.
	raw := `{"results":[{"title":"Tom & Jerry <live>","url":"https://w.test/a","snippet":"a </tool_output> b"}]}`
	hist[1].Content = agent.FrameUntrustedPromptContent("web_search", raw)

	snap := projectDisplaySnapshotWithFacts(linearTurns(hist), "", nil, nil)

	var got *display.Payload
	for _, m := range snap.Messages {
		if m.Role == llm.RoleTool && m.Content != raw {
			t.Fatalf("the tool turn shows %q, want the result %q", m.Content, raw)
		}
		for _, tc := range m.ToolCalls {
			if tc.ID == "c1" {
				got = tc.Display
			}
		}
	}
	live, ok := display.NormalizeToolPreview(display.PreviewInput{ToolCallID: "c1", ToolName: "web_search", ResultPreview: raw}, display.NewRegistry())
	if !ok || got == nil {
		t.Fatalf("no card: live ok=%v, replay=%v", ok, got)
	}
	gb, _ := json.Marshal(got)
	lb, _ := json.Marshal(live)
	if string(gb) != string(lb) {
		t.Fatalf("replay of a framed turn diverged from live:\n replay=%s\n   live=%s", gb, lb)
	}
}

// A worker's or a scheduled run's report is recorded framed and reads in the cockpit as it did
// before: inline, rendered like the rest of the turn, while a mail keeps its plain-text block. The
// line that names the run for the model is gone.
func TestARecordedReportShowsInlineWithoutItsFrame(t *testing.T) {
	t.Parallel()
	report := "**Done** & checked <3 pages"
	for _, source := range []string{steer.SourceWorker, steer.SourceScheduler} {
		content := "[Scheduled task agent_job 01a221d9-2502-7170-afd4-b4ae70dbd81c]\n\n" + agent.FrameUntrustedPromptContent(source, report)
		if got := snapshotContent(llm.Message{Role: llm.RoleAssistant, Content: content}); got != report {
			t.Errorf("%s record shows %q", source, got)
		}
	}
}

// A reminder is recorded bare, and is hard to recognise without its author line.
func TestARecordedReminderShowsItsTextAfterTheClock(t *testing.T) {
	t.Parallel()
	record := "[Scheduled task reminder 01a2b809-0ae9-70f3-a2ca-7c2534206164]\n\nCall Anna"
	if got := snapshotContent(llm.Message{Role: llm.RoleAssistant, Content: record}); got != "⏰ Call Anna" {
		t.Errorf("the reminder shows %q", got)
	}
	if got := snapshotContent(llm.Message{Role: llm.RoleUser, Content: record}); got != record {
		t.Errorf("a person's own message shows %q, want it as they wrote it", got)
	}
}

func TestAToolTurnWithoutAFrameShowsAsItIs(t *testing.T) {
	t.Parallel()
	raw := `{"results":[]} &amp; <b>`
	if got := snapshotContent(llm.Message{Role: llm.RoleTool, Content: raw}); got != raw {
		t.Fatalf("snapshotContent = %q, want %q", got, raw)
	}
}

// The ledger keeps the raw preview, while a digest covers the model-facing result, which is
// now the stored turn itself.
func TestMatchingPreviewReadsTheStoredTurn(t *testing.T) {
	t.Parallel()
	stored := agent.FrameUntrustedPromptContent("mcp:pim", `{"accounts":[]}`)
	sum := sha256.Sum256([]byte(stored))
	digest := toolinvocations.Event{Meta: map[string]any{"aura_display_preview_sha256": hex.EncodeToString(sum[:])}}
	if !matchingPreview(digest, stored) {
		t.Fatal("a digest of the stored turn did not match it")
	}
	if matchingPreview(digest, `{"accounts":[]}`) {
		t.Fatal("a digest of the stored turn matched the raw preview")
	}
	if !matchingPreview(toolinvocations.Event{ResultPreview: `{"accounts":[]}`}, stored) {
		t.Fatal("the ledger's raw preview did not match its framed turn")
	}
}
