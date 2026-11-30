package tools

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/chetto1983/aura/internal/approvaltext"
	"github.com/chetto1983/aura/internal/identityctx"
	"github.com/chetto1983/aura/internal/packs"
	"github.com/chetto1983/aura/internal/plugins"
)

// errPluginCardInvalid refuses a call whose card the backend cut short (internal/plugins
// card.go caps it at 3500 bytes): a card that does not show everything cannot be approved here.
var errPluginCardInvalid = errors.New("plugin_pack: the approval card for this plugin is too long to show here, so it was not run. " +
	"Ask the operator to do it in the cockpit, Governance → Plugins")

// ReviewCall pins an install to the commit and content digest the review read, and a removal
// to the commit installed now (map R1): the card shows exactly what runs, and the accept runs
// only that. A call nobody can be asked about needs no card, and Execute answers it in its own
// words: a caller who may not administer plugins, an installed plugin, the removal of one that
// is not, any other action.
func (t *PackTool) ReviewCall(ctx context.Context, raw json.RawMessage) (CallReview, error) {
	var a packArgs
	if json.Unmarshal(raw, &a) != nil {
		return CallReview{}, nil
	}
	action := strings.TrimSpace(a.Action)
	if action != "install" && action != "remove" {
		return CallReview{}, nil
	}
	if _, err := t.operator(ctx); err != nil {
		return CallReview{}, nil
	}
	if action == "install" {
		return t.reviewInstall(ctx, a)
	}
	return t.reviewRemove(a)
}

func (t *PackTool) reviewInstall(ctx context.Context, a packArgs) (CallReview, error) {
	if _, installed, err := t.installedFrom(a.Ref); err != nil || installed {
		return CallReview{}, err
	}
	review, err := t.Backend.Review(ctx, a.Ref)
	if err != nil {
		return CallReview{}, err
	}
	if rec, taken, err := t.Backend.Get(review.Name); err != nil || taken {
		if err != nil {
			return CallReview{}, fmt.Errorf("plugin_pack install %s: %w", review.Ref, err)
		}
		requested, _ := packs.ParseRef(a.Ref) // installedFrom parsed it already
		return CallReview{}, nameTakenError(requested, review.Directory, rec)
	}
	digest := approvalDigest("install", review.Ref, review.Commit, review.Digest)
	question, err := review.Question(digest)
	if err != nil {
		return CallReview{}, fmt.Errorf("plugin_pack install %s: %w", review.Ref, err)
	}
	return pluginCallReview(approvaltext.PluginInstallKey, question, digest, "at commit "+review.Commit, map[string]any{
		"action": a.Action, "ref": review.Ref, "commit": review.Commit, "digest": review.Digest,
	})
}

func (t *PackTool) reviewRemove(a packArgs) (CallReview, error) {
	name := strings.TrimSpace(a.Name)
	rec, installed, err := t.Backend.Get(name)
	if err != nil {
		return CallReview{}, fmt.Errorf("plugin_pack remove %q: %w", name, err)
	}
	if !installed {
		return CallReview{}, nil
	}
	digest := approvalDigest("remove", rec.Name, rec.Commit, strconv.FormatBool(a.DeleteData))
	question, err := plugins.RemovalQuestion(rec, a.DeleteData, digest)
	if err != nil {
		return CallReview{}, fmt.Errorf("plugin_pack remove %s: %w", rec.Name, err)
	}
	return pluginCallReview(approvaltext.PluginRemoveKey, question, digest, "at commit "+rec.Commit, map[string]any{
		"action": a.Action, "name": rec.Name, "commit": rec.Commit, "delete_data": a.DeleteData,
	})
}

// pluginCallReview keeps the model's action as written: the gateway judges the call by it.
func pluginCallReview(key, question, digest, ranNote string, executeArgs map[string]any) (CallReview, error) {
	card, ok := approvaltext.LineCard(key, question, digest)
	if !ok {
		return CallReview{}, errPluginCardInvalid
	}
	args, err := json.Marshal(executeArgs)
	if err != nil {
		return CallReview{}, fmt.Errorf("plugin_pack: encode the reviewed call: %w", err)
	}
	return CallReview{Needed: true, Question: question, Presentation: card, ExecuteArgs: args, RanNote: ranNote}, nil
}

// nameTakenError refuses an install whose plugin carries an installed plugin's name, which the
// backend would refuse after the accept. Whether it is the installed plugin is read from where
// the fetch found it (resolved, its directory in the repository), never from how the ref was
// written. A record installed from a bare owner/repo does not say where its plugin sat, so a
// named path gets both ways out; a bare request of that repository matched it before the fetch
// (installedFrom).
func nameTakenError(requested packs.Ref, resolved string, rec plugins.Record) error {
	installed, err := packs.ParseRef(rec.Ref)
	switch {
	case err != nil || !packs.SameRepository(installed.Source, requested.Source):
		return fmt.Errorf("plugin_pack install %s: a plugin named %s is already installed from %s, so it was not run. "+
			"To replace it, remove that one first: plugin_pack action=remove name=%s", requested, rec.Name, rec.Ref, rec.Name)
	case installed.Directory != "" && installed.Directory == resolved:
		return notRunError(upgradeHint(rec))
	case installed.Directory != "":
		return fmt.Errorf("plugin_pack install %s: this is another plugin of the same repository as the installed %s, and both are named %s, "+
			"so it was not run. To replace that one, remove it first: plugin_pack action=remove name=%s", requested, rec.Ref, rec.Name, rec.Name)
	default:
		return fmt.Errorf("plugin_pack install %s: a plugin named %s is already installed from %s, which names no path in it, so Aura "+
			"cannot tell whether it is this one; it was not run. If it is, upgrade it: plugin_pack action=upgrade name=%s. "+
			"If not, remove it first: plugin_pack action=remove name=%s", requested, rec.Name, rec.Ref, rec.Name, rec.Name)
	}
}

func upgradeHint(rec plugins.Record) string {
	return fmt.Sprintf("Plugin %s is already installed at %s (%s). "+
		"To move to the latest version on its repository's default branch: plugin_pack action=upgrade name=%s.", rec.Name, rec.Version, rec.Commit, rec.Name)
}

// installedFrom returns the plugin installed from ref, read from the records alone: a record
// keeps the canonical ref its review wrote, so no fetch is needed to know it, and any spelling
// of that ref matches (packs.Ref.Same).
func (t *PackTool) installedFrom(ref string) (plugins.Record, bool, error) {
	parsed, err := packs.ParseRef(ref)
	if err != nil {
		return plugins.Record{}, false, err
	}
	records, err := t.Backend.List()
	if err != nil {
		return plugins.Record{}, false, fmt.Errorf("plugin_pack install %s: %w", ref, err)
	}
	for _, rec := range records {
		if installed, err := packs.ParseRef(rec.Ref); err == nil && installed.Same(parsed) {
			return rec, true, nil
		}
	}
	return plugins.Record{}, false, nil
}

// requireOperatorAccept lets an install or a removal run only on the accept of exactly this
// call, and only when the identity that accepted may administer plugins, as the retired resume
// hook ruled. operator() has already checked the caller. An accept that names nobody is refused:
// the record's row policy needs an identity to decide it (migration 0160), so it never happens.
func (t *PackTool) requireOperatorAccept(ctx context.Context, raw json.RawMessage, what string) error {
	if err := RequireApproval(ctx, "plugin_pack", raw, what); err != nil {
		return err
	}
	call, _ := ApprovedCallFor(ctx)
	if call.OperatorID == identityctx.IdentityID(ctx) {
		return nil
	}
	ok, err := t.Backend.MayAdminister(ctx, call.OperatorID)
	if err != nil {
		return fmt.Errorf("plugin_pack: check who approved: %w", err)
	}
	if !ok {
		return errPluginNotOperator
	}
	return nil
}
