package agent

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/chetto1983/aura/internal/agent/tools"
	"github.com/chetto1983/aura/internal/approvaltext"
	"github.com/chetto1983/aura/internal/config"
	"github.com/chetto1983/aura/internal/gateway"
	"github.com/chetto1983/aura/internal/llm"
	"github.com/chetto1983/aura/internal/plugins"
	"github.com/google/uuid"
)

const (
	parkedPluginCommit = "0123456789abcdef0123456789abcdef01234567"
	removePluginArgs   = `{"action":"remove","name":"acme-tools"}`
)

// installedPlugin is a plugin backend holding one installed plugin, which only the owner
// identity administers, and recording the removals that reach it.
type installedPlugin struct {
	rec     plugins.Record
	removes []string
}

func (*installedPlugin) Review(context.Context, string) (plugins.Review, error) {
	return plugins.Review{}, fmt.Errorf("no repository here")
}

func (*installedPlugin) Install(context.Context, string, plugins.InstallRequest) (plugins.Report, error) {
	return plugins.Report{}, fmt.Errorf("no install here")
}

func (*installedPlugin) Upgrade(context.Context, string, string) (plugins.UpgradeReport, error) {
	return plugins.UpgradeReport{}, nil
}

func (*installedPlugin) UpgradeAll(context.Context, string) ([]plugins.UpgradeReport, error) {
	return nil, nil
}

func (p *installedPlugin) RemoveAt(_ context.Context, _, name, commit string, _ bool) (plugins.RemoveReport, error) {
	if name != p.rec.Name || commit != p.rec.Commit {
		return plugins.RemoveReport{}, plugins.ErrReinstalled
	}
	p.removes = append(p.removes, name+"@"+commit)
	return plugins.RemoveReport{Name: name}, nil
}

func (p *installedPlugin) Get(name string) (plugins.Record, bool, error) {
	return p.rec, name == p.rec.Name, nil
}

func (p *installedPlugin) List() ([]plugins.Record, error) { return []plugins.Record{p.rec}, nil }

func (*installedPlugin) MayAdminister(_ context.Context, identityID string) (bool, error) {
	return identityID == "11111111-1111-4111-8111-111111111111", nil
}

// pluginFixture is one conversation that has loaded plugin_pack's schema, over the real tool.
type pluginFixture struct {
	t         *testing.T
	backend   *installedPlugin
	sessionID string
	history   []llm.Message
}

func newPluginFixture(t *testing.T) *pluginFixture {
	return &pluginFixture{
		t: t, sessionID: uuid.Must(uuid.NewV7()).String(),
		backend: &installedPlugin{rec: plugins.Record{Name: "acme-tools", Version: "1.0.0", Ref: "acme/plugins/acme-tools", Commit: parkedPluginCommit}},
		history: []llm.Message{
			{Role: llm.RoleUser, Content: "remove the acme tools"},
			{Role: llm.RoleAssistant, ToolCalls: []llm.ToolCall{toolCall("s1", searchTool, "{}")}},
			{Role: llm.RoleTool, ToolCallID: "s1", Content: tools.RenderSpec((&tools.PackTool{}).Spec())},
		},
	}
}

func (f *pluginFixture) agent(history []llm.Message, approved []tools.ApprovedCall, rounds ...[]llm.Chunk) *LlmAgent {
	registry := tools.NewRegistry()
	registry.Register(tools.TextResponse{})
	registry.Register(&tools.PackTool{Backend: f.backend})
	return NewLlmAgent(LlmAgentConfig{
		Client: &parkClient{rounds: rounds}, LLM: llm.Config{Model: "m", Provider: "test", TotalTimeoutSec: 30},
		Registry: registry, PreviewCap: 2048, RunDir: f.t.TempDir(), SessionID: f.sessionID,
		UserTurns: history, Gateway: gateway.New(config.ProfileSingleUserHardened, &fakeReserveStore{}),
		ParkApprovals: true, ApprovedCalls: approved,
	})
}

// A plugin removal parks with the plugin's own removal card, a single once option, and the
// installed commit pinned; the accept removes that install once and tells the model the commit.
func TestPluginRemovalParksAndTheAcceptSaysTheCommit(t *testing.T) {
	f := newPluginFixture(t)
	remove := toolCall("P", "plugin_pack", removePluginArgs)
	pauses := pausesIn(runAgent(t, f.agent(f.history, nil, callsRound(remove)), personCtx()))
	if len(pauses) != 1 || pauses[0].Approval == nil || pauses[0].ToolCallID != "P" {
		t.Fatalf("pauses = %+v, want one card for P", pauses)
	}
	p, ap := pauses[0], pauses[0].Approval
	if ap.Source != approvalSourceTool || ap.Presentation.Key != approvaltext.PluginRemoveKey ||
		ap.Presentation.Params["plugin"] != `"acme-tools" "1.0.0"` || ap.RanNote != "at commit "+parkedPluginCommit {
		t.Fatalf("approval = %+v, want the plugin's removal card", ap)
	}
	if want := `{"action":"remove","commit":"` + parkedPluginCommit + `","delete_data":false,"name":"acme-tools"}`; string(ap.ExecuteArgs) != want ||
		ap.Fingerprint != tools.CallFingerprint(ap.ExecuteArgs) {
		t.Fatalf("ExecuteArgs %s, want %s fingerprinted", ap.ExecuteArgs, want)
	}
	if len(p.Options) != 1 || !strings.HasPrefix(p.Options[0].Value, "gateway_scope:once:") || p.Priority != 80 {
		t.Fatalf("pause = %+v, want one once option at the destructive priority", p)
	}
	if len(f.backend.removes) != 0 {
		t.Fatalf("the park removed %v", f.backend.removes)
	}

	accepted := tools.ApprovedCall{
		ConversationID: f.sessionID, ToolCallID: "P", ToolName: ap.ToolName, Arguments: ap.ExecuteArgs,
		Fingerprint: ap.Fingerprint, OperatorID: "11111111-1111-4111-8111-111111111111", Scope: "once",
		Brief: approvaltext.Brief(ap.Presentation), RanNote: ap.RanNote,
	}
	parked := append(slices.Clone(f.history), llm.Message{Role: llm.RoleAssistant, ToolCalls: []llm.ToolCall{remove}})
	end := toolEnd(t, runAgent(t, f.agent(parked, []tools.ApprovedCall{accepted}), personCtx()), "P")
	if end.Refused || !strings.HasPrefix(end.ResultPreview, "[Aura ran it at commit "+parkedPluginCommit+"]\n") {
		t.Fatalf("P = %+v, want the removal report under the ran note", end)
	}
	if !slices.Equal(f.backend.removes, []string{"acme-tools@" + parkedPluginCommit}) {
		t.Fatalf("removes = %v, want the reviewed install removed once", f.backend.removes)
	}
}
