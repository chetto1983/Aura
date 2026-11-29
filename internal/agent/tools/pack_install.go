package tools

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"

	"github.com/chetto1983/aura/internal/identityctx"
	"github.com/chetto1983/aura/internal/plugins"
)

// PluginBackend is the plugin backend plugin_pack installs, upgrades and removes through
// (internal/plugins.Backend). The cockpit drives the same one.
type PluginBackend interface {
	Review(ctx context.Context, ref string) (plugins.Review, error)
	Install(ctx context.Context, actor string, req plugins.InstallRequest) (plugins.Report, error)
	Upgrade(ctx context.Context, actor, name string) (plugins.UpgradeReport, error)
	UpgradeAll(ctx context.Context, actor string) ([]plugins.UpgradeReport, error)
	RemoveAt(ctx context.Context, actor, name, commit string, deleteData bool) (plugins.RemoveReport, error)
	Get(name string) (plugins.Record, bool, error)
	List() ([]plugins.Record, error)
	MayAdminister(ctx context.Context, identityID string) (bool, error)
}

var (
	errNoPluginBackend = errors.New("plugin_pack: installing, upgrading and removing plugins is not available here — " +
		"this deployment has no plugin backend (it needs AURA_PLUGINS_DIR, a database and a skills directory)")
	errPluginNotOperator = errors.New("plugin_pack: only the operator (identity.create) installs, upgrades and removes plugins. " +
		"Ask them to do it in the cockpit, Governance → Plugins, or from their own conversation")
)

// operator returns the caller when they may administer plugins.
func (t *PackTool) operator(ctx context.Context) (string, error) {
	if t.Backend == nil {
		return "", errNoPluginBackend
	}
	actor := identityctx.IdentityID(ctx)
	ok, err := t.Backend.MayAdminister(ctx, actor)
	if err != nil {
		return "", fmt.Errorf("plugin_pack: check who is asking: %w", err)
	}
	if !ok {
		return "", errPluginNotOperator
	}
	return actor, nil
}

// install runs the accepted call: the commit and digest on it are the ones the operator's card
// showed (ReviewCall). Without the accept an install of an installed plugin still says how to
// upgrade it, since the review gave it no card, and anything else is refused.
func (t *PackTool) install(ctx context.Context, raw json.RawMessage, a packArgs) (ToolResult, error) {
	actor, err := t.operator(ctx)
	if err != nil {
		return ToolResult{}, err
	}
	if err := t.requireOperatorAccept(ctx, raw, "install "+a.Ref); err != nil {
		if _, unapproved := errors.AsType[*OperatorRequiredError](err); !unapproved {
			return ToolResult{}, err
		}
		rec, installed, ierr := t.installedFrom(a.Ref)
		if ierr != nil {
			return ToolResult{}, ierr
		}
		if !installed {
			return ToolResult{}, err
		}
		return NewResult(ctx, fmt.Sprintf("Plugin %s is already installed at %s (%s). "+
			"To move to the latest version on its repository's default branch: plugin_pack action=upgrade name=%s.\n", rec.Name, rec.Version, rec.Commit, rec.Name))
	}
	report, err := t.Backend.Install(ctx, actor, plugins.InstallRequest{Ref: a.Ref, Commit: a.Commit, Digest: a.Digest})
	if err != nil && !report.Started() {
		return ToolResult{}, fmt.Errorf("plugin_pack install %s: %w", a.Ref, err)
	}
	return NewResult(ctx, installReport(report, err))
}

// remove runs the accepted removal once, and only of the install its card named: the backend
// refuses it, inside its lock, once a reinstall at another commit has landed since the review.
func (t *PackTool) remove(ctx context.Context, raw json.RawMessage, a packArgs) (ToolResult, error) {
	actor, err := t.operator(ctx)
	if err != nil {
		return ToolResult{}, err
	}
	name := strings.TrimSpace(a.Name)
	rec, ok, err := t.Backend.Get(name)
	if err != nil {
		return ToolResult{}, fmt.Errorf("plugin_pack remove %q: %w", name, err)
	}
	if !ok {
		return ToolResult{}, fmt.Errorf("plugin_pack: %q is not installed", name)
	}
	if err := t.requireOperatorAccept(ctx, raw, "remove "+rec.Name); err != nil {
		return ToolResult{}, err
	}
	report, err := t.Backend.RemoveAt(ctx, actor, rec.Name, a.Commit, a.DeleteData)
	if errors.Is(err, plugins.ErrReinstalled) {
		return ToolResult{}, notRunError(fmt.Sprintf("The removal of plugin %s was approved at commit %s, but it was not run: %v. "+
			"Call it again if it is still needed.", rec.Name, a.Commit, err))
	}
	if err != nil && !report.Started() {
		return ToolResult{}, fmt.Errorf("plugin_pack remove %s: %w", rec.Name, err)
	}
	return NewResult(ctx, removeReport(report, err))
}

// installReport is the account of an install. One that stopped part way says why first, then
// what landed: the tree is claimed and some of it may be live, which the operator must know.
func installReport(r plugins.Report, stopped error) string {
	var b strings.Builder
	plugin := strings.TrimSpace(r.Review.Name + " " + r.Review.Version)
	if stopped != nil {
		slog.Warn("plugin_pack: the install stopped part way", "plugin", r.Review.Name, "err", stopped)
		fmt.Fprintf(&b, "The install of plugin %s from %s@%s stopped part way: %v\nWhat it did:\n", plugin, r.Review.Ref, r.Review.Commit, stopped)
	} else {
		fmt.Fprintf(&b, "Installed plugin %s from %s@%s.\n", plugin, r.Review.Ref, r.Review.Commit)
	}
	writeSteps(&b, "skills", r.Skills)
	writeSteps(&b, "connectors", r.Connectors)
	if slices.ContainsFunc(r.Connectors, func(s plugins.Step) bool { return s.Outcome == plugins.OutcomeAttention }) {
		b.WriteString("A connector that needs attention waits for the operator, who authorizes it in the cockpit: Governance → MCP servers.\n")
	}
	return b.String()
}

// removeReport is the account of a removal. One that stopped part way says why, and that a
// second removal finishes the job.
func removeReport(r plugins.RemoveReport, stopped error) string {
	var b strings.Builder
	switch {
	case stopped != nil:
		slog.Warn("plugin_pack: the removal stopped part way", "plugin", r.Name, "err", stopped)
		fmt.Fprintf(&b, "The removal of plugin %s stopped part way: %v\nRemoving it again finishes the job. What it did:\n", r.Name, stopped)
	case r.DataDeleted:
		fmt.Fprintf(&b, "Removed plugin %s. Its data was deleted in your box.\n", r.Name)
	default:
		fmt.Fprintf(&b, "Removed plugin %s. Its data was kept.\n", r.Name)
	}
	writeSteps(&b, "skills", r.Skills)
	writeSteps(&b, "connectors", r.Connectors)
	return b.String()
}

func writeSteps(b *strings.Builder, label string, steps []plugins.Step) {
	fmt.Fprintf(b, "%s:\n", label)
	if len(steps) == 0 {
		b.WriteString("- none\n")
		return
	}
	for _, s := range steps {
		fmt.Fprintf(b, "- %s: %s", s.Name, s.Outcome)
		if s.Reason != "" {
			fmt.Fprintf(b, " — %s", s.Reason)
		}
		b.WriteString("\n")
	}
}
