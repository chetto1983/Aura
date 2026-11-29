package tools

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/chetto1983/aura/internal/packs"
	"github.com/chetto1983/aura/internal/plugins"
)

func upgradedReport() plugins.UpgradeReport {
	return plugins.UpgradeReport{
		Name: "broker-analysis", FromVersion: "0.1.1", FromCommit: pluginCommit,
		Version: "0.3.0", Commit: pluginCommitB, Applied: true,
		Skills:     []plugins.Step{{Name: "risk-analysis", Outcome: plugins.OutcomeOK, Reason: "updated"}},
		Connectors: []plugins.Step{{Name: "broker-analysis", Outcome: plugins.OutcomeOK}},
	}
}

// Codex upgrades with no question: the operator trusted the source at install, and an upgrade
// reads the same ref.
func TestPluginPackUpgradeRunsWithoutACard(t *testing.T) {
	t.Parallel()
	b := newFakePluginBackend()
	b.upgrade = upgradedReport()
	const upgrade = `{"action":"upgrade","name":"broker-analysis"}`
	if review := reviewPlugin(t, pluginTool(b), pluginAdmin, upgrade); review.Needed {
		t.Fatalf("an upgrade needs a card: %+v", review)
	}
	res, err := callPlugin(t, pluginTool(b), pluginAdmin, upgrade)
	if err != nil {
		t.Fatalf("Execute: %v", err)
	}
	for _, want := range []string{
		"Upgraded plugin broker-analysis from 0.1.1 (" + pluginCommit + ") to 0.3.0 (" + pluginCommitB + ")",
		"- risk-analysis: ok — updated",
		"- broker-analysis: ok",
	} {
		if !strings.Contains(res.Preview, want) {
			t.Errorf("result lacks %q:\n%s", want, res.Preview)
		}
	}
	if !slices.Equal(b.upgrades, []string{"broker-analysis"}) || !slices.Equal(b.actors, []string{pluginAdmin}) {
		t.Errorf("upgrades %v by %v", b.upgrades, b.actors)
	}
}

func TestPluginPackUpgradeSaysUpToDate(t *testing.T) {
	t.Parallel()
	b := newFakePluginBackend()
	b.upgrade = plugins.UpgradeReport{Name: "broker-analysis", Version: "0.3.0", Commit: pluginCommitB, UpToDate: true}
	res, err := callPlugin(t, pluginTool(b), pluginAdmin, `{"action":"upgrade","name":"broker-analysis"}`)
	if err != nil || !strings.Contains(res.Preview, "broker-analysis is up to date at 0.3.0 ("+pluginCommitB+")") {
		t.Fatalf("Execute = (%q, %v)", res.Preview, err)
	}
}

// At the same commit the upgrade reinstalled a missing connector: the report says so rather
// than an upgrade from a version to itself.
func TestPluginPackUpgradeSaysAReinstall(t *testing.T) {
	t.Parallel()
	b := newFakePluginBackend()
	b.upgrade = upgradedReport()
	b.upgrade.FromVersion, b.upgrade.FromCommit = b.upgrade.Version, b.upgrade.Commit
	res, err := callPlugin(t, pluginTool(b), pluginAdmin, `{"action":"upgrade","name":"broker-analysis"}`)
	if err != nil || !strings.Contains(res.Preview, "Reinstalled plugin broker-analysis at 0.3.0 ("+pluginCommitB+"): a connector of it was missing.") {
		t.Fatalf("Execute = (%q, %v)", res.Preview, err)
	}
}

func TestPluginPackUpgradeWithoutANameUpgradesEveryPlugin(t *testing.T) {
	t.Parallel()
	b := newFakePluginBackend()
	b.upgrade = upgradedReport()
	res, err := callPlugin(t, pluginTool(b), pluginAdmin, `{"action":"upgrade"}`)
	if err != nil {
		t.Fatalf("Execute: %v", err)
	}
	if !slices.Equal(b.upgrades, []string{"*"}) || !strings.Contains(res.Preview, "Upgraded plugin broker-analysis") ||
		!strings.Contains(res.Preview, "other is up to date at 1.0.0") {
		t.Errorf("upgrades %v, result:\n%s", b.upgrades, res.Preview)
	}
}

func TestPluginPackUpgradeAllNamesEachFailure(t *testing.T) {
	t.Parallel()
	b := newFakePluginBackend()
	b.upgrade = upgradedReport()
	b.upgradeErr = errors.New("third: github is unreachable")
	res, err := callPlugin(t, pluginTool(b), pluginAdmin, `{"action":"upgrade"}`)
	if err != nil || !strings.Contains(res.Preview, "Some upgrades failed: third: github is unreachable") ||
		!strings.Contains(res.Preview, "Upgraded plugin broker-analysis") {
		t.Fatalf("Execute = (%q, %v)", res.Preview, err)
	}
}

func TestPluginPackUpgradeRolledBackIsAnError(t *testing.T) {
	t.Parallel()
	b := newFakePluginBackend()
	b.upgradeErr = fmt.Errorf("%w: broker-analysis stays at 0.1.1: connector broker-analysis: handshake failed", plugins.ErrUpgradeRolledBack)
	_, err := callPlugin(t, pluginTool(b), pluginAdmin, `{"action":"upgrade","name":"broker-analysis"}`)
	if !errors.Is(err, plugins.ErrUpgradeRolledBack) || !strings.Contains(err.Error(), "stays at 0.1.1") {
		t.Fatalf("Execute = %v, want the rollback", err)
	}
}

func TestPluginPackUpgradeStoppedPartWaySaysWhatItDid(t *testing.T) {
	t.Parallel()
	b := newFakePluginBackend()
	b.upgrade = upgradedReport()
	b.upgradeErr = errors.New("write the record: disk full")
	res, err := callPlugin(t, pluginTool(b), pluginAdmin, `{"action":"upgrade","name":"broker-analysis"}`)
	if err != nil || !strings.Contains(res.Preview, "The upgrade of plugin broker-analysis to 0.3.0 stopped part way: write the record: disk full") ||
		!strings.Contains(res.Preview, "- risk-analysis: ok — updated") {
		t.Fatalf("Execute = (%q, %v)", res.Preview, err)
	}
}

func TestPluginPackUpgradeRefusesAMember(t *testing.T) {
	t.Parallel()
	b := newFakePluginBackend()
	_, err := callPlugin(t, pluginTool(b), "member-1", `{"action":"upgrade","name":"broker-analysis"}`)
	if !errors.Is(err, errPluginNotOperator) || len(b.upgrades) != 0 {
		t.Fatalf("Execute = %v, upgrades %v", err, b.upgrades)
	}
}

// On 2026-10-25 an install of the installed broker plugin put a card with nothing on it in
// front of the operator, and failed after the accept. It now says what is installed and how to
// upgrade it, with no card, read from the plugin records alone: neither the review nor the call
// fetches the repository for it.
func TestPluginPackInstallOfAnInstalledPluginPointsToUpgrade(t *testing.T) {
	t.Parallel()
	b := newFakePluginBackend()
	b.records["broker-analysis"] = plugins.Record{Name: "broker-analysis", Version: "0.1.1", Ref: pluginRef, Commit: pluginCommit, Phase: plugins.PhaseInstalled}
	tool := pluginTool(b)
	// GitHub resolves an owner and a repository whatever their case, so both spell this plugin.
	for _, args := range []string{pluginProposal, `{"action":"install","ref":" Chetto1983/Broker-Analysis-MCP/broker-analysis/ "}`} {
		if review := reviewPlugin(t, tool, pluginAdmin, args); review.Needed {
			t.Fatalf("%s: an installed plugin got a card: %+v", args, review)
		}
		res, err := callPlugin(t, tool, pluginAdmin, args)
		if err != nil {
			t.Fatalf("%s: Execute: %v", args, err)
		}
		for _, want := range []string{
			"broker-analysis is already installed at 0.1.1 (" + pluginCommit + ")",
			`plugin_pack action=upgrade name=broker-analysis`,
		} {
			if !strings.Contains(res.Preview, want) {
				t.Errorf("%s: result lacks %q:\n%s", args, want, res.Preview)
			}
		}
	}
	if b.reviews != 0 {
		t.Errorf("the repository was fetched %d times for the upgrade hint", b.reviews)
	}
}

// Without an accept, an install reads the records once and is refused when nothing installed
// matches; a records failure is said as itself, never as an operator who is not in the run.
func TestUnapprovedInstallReadsOnlyTheRecords(t *testing.T) {
	t.Parallel()
	b := newFakePluginBackend()
	if _, err := callPlugin(t, pluginTool(b), pluginAdmin, pluginProposal); !errors.As(err, new(*OperatorRequiredError)) {
		t.Fatalf("err = %v, want the operator-required refusal", err)
	}
	b.listErr = errors.New("read the plugin records: permission denied")
	if _, err := callPlugin(t, pluginTool(b), pluginAdmin, pluginProposal); !errors.Is(err, b.listErr) || errors.As(err, new(*OperatorRequiredError)) {
		t.Fatalf("err = %v, want the records failure itself", err)
	}
	if b.reviews != 0 || len(b.installs) != 0 {
		t.Fatalf("reviews %d, installs %v; want neither", b.reviews, b.installs)
	}
}

func TestPluginPackShowSaysWhatIsInstalledHere(t *testing.T) {
	t.Parallel()
	b := newFakePluginBackend()
	b.records["sales"] = plugins.Record{Name: "sales", Version: "1.2.0", Commit: pluginCommit, Phase: plugins.PhaseInstalled}
	tool := pluginTool(b)
	tool.Resolve = func(context.Context, packs.Ref) ([]packs.Pack, error) { return packFixture(), nil }
	res, err := callPack(t, tool, `{"action":"show","ref":"anthropics/knowledge-work-plugins/sales"}`)
	if err != nil {
		t.Fatalf("Execute: %v", err)
	}
	if want := "installed here: 1.2.0 at " + pluginCommit + " — the repository has 1.3.0: plugin_pack action=upgrade name=sales"; !strings.Contains(res.Preview, want) {
		t.Errorf("result lacks %q:\n%s", want, res.Preview)
	}

	delete(b.records, "sales")
	res, err = callPack(t, tool, `{"action":"show","ref":"anthropics/knowledge-work-plugins/sales"}`)
	if err != nil || !strings.Contains(res.Preview, "installed here: no") {
		t.Errorf("Execute = (%q, %v), want it said the plugin is not installed", res.Preview, err)
	}
}
