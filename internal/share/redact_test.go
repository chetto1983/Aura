package share

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/chetto1983/aura/internal/agent"
	"github.com/chetto1983/aura/internal/llm"
)

// The public page prints a turn as text, so its reader gets a watch record's lines, not the frame
// the model reads them in. What a person typed is theirs and stays as it is.
func TestAShareShowsAWatchRecordWithoutItsFrame(t *testing.T) {
	quoted := `1. Mario <m@x.it>: Fermo linea & pompa`
	framed := "Mail alert for work.\n" + agent.FrameUntrustedPromptContent(agent.WatchRecordSource, quoted)
	msgs := []llm.Message{{Role: llm.RoleAssistant, Content: framed}, {Role: llm.RoleUser, Content: framed}}

	snap, err := BuildSnapshot(ConvMeta{Title: "t", Model: "m"}, Branch{Messages: msgs}, nil, time.Now())
	if err != nil {
		t.Fatalf("BuildSnapshot: %v", err)
	}
	if got := snap.Turns[0].Text; got != "Mail alert for work.\n"+quoted {
		t.Fatalf("assistant turn = %q", got)
	}
	if got := snap.Turns[1].Text; got != framed {
		t.Fatalf("user turn = %q", got)
	}
}

func TestAShareShowsAScheduledRecordWithoutItsTaskID(t *testing.T) {
	record := "[Scheduled task reminder 01a2b809-0ae9-70f3-a2ca-7c2534206164]\n\nCall Anna"
	msgs := []llm.Message{{Role: llm.RoleAssistant, Content: record}, {Role: llm.RoleUser, Content: record}}

	snap, err := BuildSnapshot(ConvMeta{Title: "t", Model: "m"}, Branch{Messages: msgs}, nil, time.Now())
	if err != nil {
		t.Fatalf("BuildSnapshot: %v", err)
	}
	if got := snap.Turns[0].Text; got != "⏰ Call Anna" {
		t.Fatalf("assistant turn = %q", got)
	}
	if got := snap.Turns[1].Text; got != record {
		t.Fatalf("user turn = %q", got)
	}
}

// TestSnapshotKeepsToolNamesDropsArgs asserts both send_file and shell_exec
// survive in ToolNames while their Arguments JSON (L-01) never appears
// anywhere in the marshalled snapshot.
func TestSnapshotKeepsToolNamesDropsArgs(t *testing.T) {
	msgs := []llm.Message{
		{
			Role: llm.RoleAssistant,
			ToolCalls: []llm.ToolCall{
				toolCall("call_send", "send_file", `{"path":"/abs/secret/results.xlsx"}`),
				toolCall("call_shell", "shell_exec", `{"command":"cat /etc/passwd"}`),
			},
		},
	}
	snap, err := BuildSnapshot(ConvMeta{Title: "t", Model: "m"}, Branch{Messages: msgs}, nil, time.Now())
	if err != nil {
		t.Fatalf("BuildSnapshot: %v", err)
	}
	if len(snap.Turns) != 1 {
		t.Fatalf("want 1 turn, got %d", len(snap.Turns))
	}
	got := snap.Turns[0].ToolNames
	want := []string{"send_file", "shell_exec"}
	if len(got) != len(want) || got[0] != want[0] || got[1] != want[1] {
		t.Fatalf("ToolNames = %v, want %v", got, want)
	}
	data, err := json.Marshal(snap)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	body := string(data)
	if strings.Contains(body, "/abs/") || strings.Contains(body, "/etc/") {
		t.Errorf("marshalled snapshot leaked tool-call argument content: %s", body)
	}
}

// TestSnapshotToolNamesOrderAndDuplicates: call order is preserved, a
// duplicate tool name is reported twice (collapsing would misreport
// provenance), and a blank/whitespace-only name is dropped.
func TestSnapshotToolNamesOrderAndDuplicates(t *testing.T) {
	msgs := []llm.Message{
		{
			Role: llm.RoleAssistant,
			ToolCalls: []llm.ToolCall{
				toolCall("call_1", "send_file", `{"path":"/a"}`),
				toolCall("call_2", "send_file", `{"path":"/b"}`),
				toolCall("call_3", "   ", `{}`),
				toolCall("call_4", "shell_exec", `{}`),
			},
		},
	}
	snap, err := BuildSnapshot(ConvMeta{Title: "t", Model: "m"}, Branch{Messages: msgs}, nil, time.Now())
	if err != nil {
		t.Fatalf("BuildSnapshot: %v", err)
	}
	want := []string{"send_file", "send_file", "shell_exec"}
	got := snap.Turns[0].ToolNames
	if len(got) != len(want) {
		t.Fatalf("ToolNames = %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("ToolNames[%d] = %q, want %q (order/dedup must be preserved, not collapsed)", i, got[i], want[i])
		}
	}
}

// TestSnapshotToolNamesOmittedWhenEmpty: no tool calls ⇒ ToolNames is
// nil/empty and the `tool_names` key is omitted from the marshalled JSON
// (omitempty).
func TestSnapshotToolNamesOmittedWhenEmpty(t *testing.T) {
	msgs := []llm.Message{{Role: llm.RoleAssistant, Content: "no tools here"}}
	snap, err := BuildSnapshot(ConvMeta{Title: "t", Model: "m"}, Branch{Messages: msgs}, nil, time.Now())
	if err != nil {
		t.Fatalf("BuildSnapshot: %v", err)
	}
	if len(snap.Turns[0].ToolNames) != 0 {
		t.Fatalf("ToolNames = %v, want empty", snap.Turns[0].ToolNames)
	}
	data, err := json.Marshal(snap.Turns[0])
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	if strings.Contains(string(data), "tool_names") {
		t.Fatalf("tool_names key present despite omitempty: %s", data)
	}
}

// TestSnapshotToolNamesNilWhenAllBlank pins toolNames' normalization
// guarantee precisely: when every call's name is blank/whitespace (so
// nothing survives the loop), ToolNames must be exactly nil — not a
// non-nil empty slice `make` would otherwise leave behind. A mutation that
// deletes the trailing `if len(names) == 0 { return nil }` guard is
// wire-invisible (omitempty drops both nil and empty-non-nil identically)
// but IS a real Go-value regression; this test pins the value directly via
// `!= nil`, not just len==0, so that mutant is caught here rather than
// waved through as equivalent.
func TestSnapshotToolNamesNilWhenAllBlank(t *testing.T) {
	msgs := []llm.Message{
		{
			Role:      llm.RoleAssistant,
			ToolCalls: []llm.ToolCall{toolCall("call_1", "   ", `{}`)},
		},
	}
	snap, err := BuildSnapshot(ConvMeta{Title: "t", Model: "m"}, Branch{Messages: msgs}, nil, time.Now())
	if err != nil {
		t.Fatalf("BuildSnapshot: %v", err)
	}
	if snap.Turns[0].ToolNames != nil {
		t.Fatalf("ToolNames = %#v, want exactly nil (not a non-nil empty slice)", snap.Turns[0].ToolNames)
	}
}

// TestSnapshotArtifactAllowlist: only the four allowlisted keys survive.
// ArtifactMeta itself carries no Path field, so a caller has nowhere to
// smuggle one through — this is asserted both behaviorally (the built
// SnapshotArtifact matches exactly) and structurally (reflection over the
// ArtifactMeta type).
func TestSnapshotArtifactAllowlist(t *testing.T) {
	artifacts := []ArtifactMeta{
		{AssetID: "asset-1", FileName: "results.xlsx", MIMEType: "application/vnd.ms-excel", SizeBytes: 4096},
	}
	snap, err := BuildSnapshot(ConvMeta{Title: "t", Model: "m"}, Branch{}, artifacts, time.Now())
	if err != nil {
		t.Fatalf("BuildSnapshot: %v", err)
	}
	if len(snap.Artifacts) != 1 {
		t.Fatalf("want 1 artifact, got %d", len(snap.Artifacts))
	}
	want := SnapshotArtifact{AssetID: "asset-1", FileName: "results.xlsx", MIMEType: "application/vnd.ms-excel", SizeBytes: 4096}
	if snap.Artifacts[0] != want {
		t.Fatalf("SnapshotArtifact = %+v, want %+v", snap.Artifacts[0], want)
	}

	rt := reflect.TypeFor[ArtifactMeta]()
	for field := range rt.Fields() {
		if strings.EqualFold(field.Name, "path") {
			t.Fatalf("ArtifactMeta must not have a Path field: found %s", field.Name)
		}
	}
}

// Migration 0164: an interrupted round's turn carries its reason code so the share page says it in
// its reader's language; the code follows its message's index through the dropped tool and system
// turns, and its English text stays beside it for the JSON export.
func TestAShareCarriesTheReasonCodeOfAnInterruptedRound(t *testing.T) {
	notice := "[run interrupted before it produced an answer: the run was stopped; the question above is unanswered — send it again to retry]"
	branch := Branch{
		Messages: []llm.Message{
			{Role: llm.RoleSystem, Content: "you are aura"},
			{Role: llm.RoleUser, Content: "summarise the report"},
			{Role: llm.RoleAssistant, Content: notice},
			{Role: llm.RoleUser, Content: "summarise the report"},
			{Role: llm.RoleAssistant, Content: notice},
		},
		Interrupted: map[int]string{2: "stopped"},
	}
	snap, err := BuildSnapshot(ConvMeta{Title: "t", Model: "m"}, branch, nil, time.Now())
	if err != nil {
		t.Fatalf("BuildSnapshot: %v", err)
	}
	var got []string
	for _, turn := range snap.Turns {
		got = append(got, turn.Interrupted)
	}
	if want := []string{"", "stopped", "", ""}; !reflect.DeepEqual(got, want) {
		t.Fatalf("interrupted codes = %q, want %q", got, want)
	}
	if snap.Turns[1].Text != notice {
		t.Fatalf("the marked turn's text = %q, want the stored sentence kept for the exports", snap.Turns[1].Text)
	}
	data, err := snap.JSON()
	if err != nil {
		t.Fatalf("JSON: %v", err)
	}
	if strings.Count(string(data), `"interrupted"`) != 1 {
		t.Fatalf("JSON carries the code on other turns too, or not at all: %s", data)
	}
}
