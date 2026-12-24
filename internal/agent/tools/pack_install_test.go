package tools

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/chetto1983/aura/internal/identityctx"
	"github.com/chetto1983/aura/internal/packs"
	"github.com/chetto1983/aura/internal/plugins"
)

const (
	pluginRef      = "chetto1983/broker-analysis-mcp/broker-analysis"
	pluginCommit   = "0123456789abcdef0123456789abcdef01234567"
	pluginCommitB  = "fedcba9876543210fedcba9876543210fedcba98"
	pluginDigest   = "1111111111111111111111111111111111111111111111111111111111111111"
	pluginAdmin    = "admin-1"
	pluginSession  = "conv-plugin"
	pluginProposal = `{"action":"install","ref":"` + pluginRef + `"}`
)

// fakePluginBackend answers as internal/plugins.Backend does, recording what reached it.
type fakePluginBackend struct {
	review    plugins.Review
	reviewErr error
	installErr,
	removeErr error
	// partial makes a failing write fail after it began, as one past the claim does: the report
	// then says what was done. Otherwise a failure is a refusal, with an empty report.
	partial    bool
	records    map[string]plugins.Record
	listErr    error
	reviews    int
	installs   []plugins.InstallRequest
	removes    []string
	actors     []string
	upgrade    plugins.UpgradeReport
	upgradeErr error
	upgrades   []string
}

func newFakePluginBackend() *fakePluginBackend {
	return &fakePluginBackend{
		review: plugins.Review{
			Ref: pluginRef, Commit: pluginCommit, Digest: pluginDigest,
			Name: "broker-analysis", Version: "0.1.1", Format: packs.FormatAgentPlugins,
			Skills:     []plugins.SkillEntry{{Name: "broker-report", Hash: "h"}},
			Connectors: []plugins.Connector{{Name: "broker-analysis", Placement: plugins.PlacementBox}},
		},
		records: map[string]plugins.Record{},
	}
}

func (f *fakePluginBackend) Review(_ context.Context, _ string) (plugins.Review, error) {
	f.reviews++
	return f.review, f.reviewErr
}

func (f *fakePluginBackend) Install(_ context.Context, actor string, req plugins.InstallRequest) (plugins.Report, error) {
	f.installs = append(f.installs, req)
	f.actors = append(f.actors, actor)
	if f.installErr != nil && !f.partial {
		return plugins.Report{}, f.installErr
	}
	return plugins.Report{
		Review: f.review,
		Skills: []plugins.Step{{Name: "broker-report", Outcome: plugins.OutcomeOK}},
		Connectors: []plugins.Step{
			{Name: "broker-analysis", Outcome: plugins.OutcomeOK},
			{Name: "broker-cloud", Outcome: plugins.OutcomeAttention, Reason: "401 Unauthorized"},
		},
	}, f.installErr
}

// RemoveAt refuses another commit than the installed one, as the backend does inside its lock.
func (f *fakePluginBackend) RemoveAt(_ context.Context, actor, name, commit string, deleteData bool) (plugins.RemoveReport, error) {
	if rec := f.records[name]; rec.Commit != commit {
		return plugins.RemoveReport{}, fmt.Errorf("%w: %s is now at commit %s", plugins.ErrReinstalled, name, rec.Commit)
	}
	f.removes = append(f.removes, name+" data="+strconv.FormatBool(deleteData))
	f.actors = append(f.actors, actor)
	if f.removeErr != nil && !f.partial {
		return plugins.RemoveReport{}, f.removeErr
	}
	return plugins.RemoveReport{
		Name:        name,
		Skills:      []plugins.Step{{Name: "broker-report", Outcome: plugins.OutcomeSkipped, Reason: "changed since install"}},
		DataDeleted: deleteData,
	}, f.removeErr
}

func (f *fakePluginBackend) Upgrade(_ context.Context, actor, name string) (plugins.UpgradeReport, error) {
	f.upgrades = append(f.upgrades, name)
	f.actors = append(f.actors, actor)
	return f.upgrade, f.upgradeErr
}

func (f *fakePluginBackend) UpgradeAll(_ context.Context, actor string) ([]plugins.UpgradeReport, error) {
	f.upgrades = append(f.upgrades, "*")
	f.actors = append(f.actors, actor)
	return []plugins.UpgradeReport{f.upgrade, {Name: "other", Version: "1.0.0", Commit: pluginCommit, UpToDate: true}}, f.upgradeErr
}

func (f *fakePluginBackend) Get(name string) (plugins.Record, bool, error) {
	rec, ok := f.records[name]
	return rec, ok, nil
}

func (f *fakePluginBackend) List() ([]plugins.Record, error) {
	return slices.Collect(maps.Values(f.records)), f.listErr
}

func (f *fakePluginBackend) MayAdminister(_ context.Context, identityID string) (bool, error) {
	return identityID == pluginAdmin, nil
}

func pluginTool(b PluginBackend) *PackTool {
	return &PackTool{Backend: b}
}

func callPlugin(t *testing.T, tool *PackTool, identity, args string) (ToolResult, error) {
	t.Helper()
	ctx := WithToolCallContext(t.Context(), pluginSession, "call-1", t.TempDir(), 1<<16)
	return tool.Execute(identityctx.WithIdentityID(ctx, identity), json.RawMessage(args))
}

func sha(parts ...string) string {
	sum := sha256.Sum256([]byte(strings.Join(parts, "\x00")))
	return hex.EncodeToString(sum[:])
}

// A member is refused in words that send them to the operator, before the plugin is ever read.
func TestPluginPackRefusesAMember(t *testing.T) {
	t.Parallel()
	b := newFakePluginBackend()
	b.records["broker-analysis"] = plugins.Record{Name: "broker-analysis", Ref: pluginRef, Commit: pluginCommit}
	tool := pluginTool(b)

	for _, args := range []string{pluginProposal, `{"action":"remove","name":"broker-analysis"}`} {
		_, err := callPlugin(t, tool, "member-1", args)
		if err == nil || !strings.Contains(err.Error(), "Strumenti → Pacchetti") {
			t.Fatalf("%s: err = %v, want a refusal naming Strumenti → Pacchetti", args, err)
		}
	}
	if b.reviews != 0 {
		t.Errorf("a member's request reached the review %d times", b.reviews)
	}
}

func TestPluginPackWithoutABackendSaysSo(t *testing.T) {
	t.Parallel()
	tool := &PackTool{}
	for _, args := range []string{pluginProposal, `{"action":"remove","name":"broker-analysis"}`} {
		if review := reviewPlugin(t, tool, pluginAdmin, args); review.Needed {
			t.Errorf("%s: a card with no backend to run it: %+v", args, review)
		}
		if _, err := callPlugin(t, tool, pluginAdmin, args); err == nil || !strings.Contains(err.Error(), "not available") {
			t.Errorf("%s: err = %v, want it to say installing is not available", args, err)
		}
	}
}

func TestPluginPackSurfacesBackendFailures(t *testing.T) {
	t.Parallel()
	boom := errors.New("fetch chetto1983/broker-analysis-mcp: exit status 128")

	b := newFakePluginBackend()
	tool := pluginTool(b)
	review := reviewPlugin(t, tool, pluginAdmin, pluginProposal)
	b.installErr = boom
	if _, err := executePlugin(t, tool, pluginAdmin, acceptPlugin(review), review.ExecuteArgs); !errors.Is(err, boom) {
		t.Errorf("install failure: err = %v", err)
	}

	if _, err := callPlugin(t, tool, pluginAdmin, `{"action":"remove","name":"nope"}`); err == nil || !strings.Contains(err.Error(), "not installed") {
		t.Errorf("remove of an unknown plugin: err = %v", err)
	}
}

// A write that stopped part way changed something, so the agent reads what was done beside why
// it stopped, and can tell the operator.
func TestPluginPackReportsWhatAPartialWriteDid(t *testing.T) {
	t.Parallel()
	stop := errors.New("save the connectors of broker-analysis: database is unreachable")
	b := newFakePluginBackend()
	b.installErr, b.removeErr, b.partial = stop, stop, true
	tool := pluginTool(b)
	for _, proposal := range []string{pluginProposal, `{"action":"remove","name":"broker-analysis"}`} {
		// An install is proposed for a plugin not installed yet, a removal for an installed one.
		if strings.Contains(proposal, `"remove"`) {
			b.records["broker-analysis"] = plugins.Record{Name: "broker-analysis", Ref: pluginRef, Commit: pluginCommit, Version: "0.1.1"}
		}
		review := reviewPlugin(t, tool, pluginAdmin, proposal)
		res, err := executePlugin(t, tool, pluginAdmin, acceptPlugin(review), review.ExecuteArgs)
		if err != nil {
			t.Fatalf("%s: a partial write answered only its error: %v", proposal, err)
		}
		for _, want := range []string{"stopped part way", "database is unreachable", "broker-report: "} {
			if !strings.Contains(res.Preview, want) {
				t.Errorf("%s: the report misses %q:\n%s", proposal, want, res.Preview)
			}
		}
	}
}
