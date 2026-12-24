package tools

import (
	"encoding/json"
	"errors"
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/chetto1983/aura/internal/approvaltext"
	"github.com/chetto1983/aura/internal/identityctx"
	"github.com/chetto1983/aura/internal/plugins"
)

const pluginCallID = "call-plugin"

func reviewPlugin(t *testing.T, tool *PackTool, identity, args string) CallReview {
	t.Helper()
	ctx := identityctx.WithIdentityID(ctxWith(t, pluginSession, pluginCallID), identity)
	review, err := tool.ReviewCall(ctx, json.RawMessage(args))
	if err != nil {
		t.Fatalf("ReviewCall(%s): %v", args, err)
	}
	return review
}

// acceptPlugin is the operator's accept of a reviewed plugin call, as the prelude carries it.
func acceptPlugin(review CallReview) ApprovedCall {
	return ApprovedCall{
		ConversationID: pluginSession, ToolCallID: pluginCallID, ToolName: "plugin_pack",
		Arguments: review.ExecuteArgs, Fingerprint: CallFingerprint(review.ExecuteArgs), OperatorID: pluginAdmin,
		RanNote: review.RanNote, Brief: approvaltext.Brief(review.Presentation),
	}
}

func executePlugin(t *testing.T, tool *PackTool, identity string, accept ApprovedCall, args json.RawMessage) (ToolResult, error) {
	t.Helper()
	ctx := identityctx.WithIdentityID(ctxWith(t, pluginSession, pluginCallID), identity)
	return tool.Execute(WithApprovedCalls(ctx, []ApprovedCall{accept}), args)
}

func decoded(t *testing.T, raw json.RawMessage) map[string]any {
	t.Helper()
	var out map[string]any
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatalf("ExecuteArgs %s: %v", raw, err)
	}
	return out
}

// The card names the commit and content digest the review read, and the accept installs exactly
// those, whatever commit or digest the model wrote: the operator approves what runs.
func TestPluginReviewPinsTheReviewedCommitAndDigest(t *testing.T) {
	t.Parallel()
	b := newFakePluginBackend()
	tool := pluginTool(b)
	review := reviewPlugin(t, tool, pluginAdmin,
		`{"action":"install","ref":"`+pluginRef+`","commit":"`+pluginCommitB+`","digest":"forged"}`)

	digest := sha("install", pluginRef, pluginCommit, pluginDigest)
	question, err := b.review.Question(digest)
	if err != nil {
		t.Fatal(err)
	}
	card, ok := approvaltext.LineCard(approvaltext.PluginInstallKey, question, digest)
	if !ok {
		t.Fatal("the install question derives no card")
	}
	if !review.Needed || review.Question != question || review.Presentation.Key != card.Key || !maps.Equal(review.Presentation.Params, card.Params) {
		t.Fatalf("review = %+v, want the install card of %s", review, digest)
	}
	if want := map[string]any{"action": "install", "ref": pluginRef, "commit": pluginCommit, "digest": pluginDigest}; !maps.Equal(decoded(t, review.ExecuteArgs), want) {
		t.Errorf("ExecuteArgs = %s, want %v", review.ExecuteArgs, want)
	}
	if review.RanNote != "at commit "+pluginCommit || review.StandingAction != "" || review.Binding != "" {
		t.Errorf("ran note %q, standing %q, binding %q", review.RanNote, review.StandingAction, review.Binding)
	}
	if len(b.installs) != 0 {
		t.Fatalf("the review installed: %v", b.installs)
	}

	res, err := executePlugin(t, tool, pluginAdmin, acceptPlugin(review), review.ExecuteArgs)
	if err != nil {
		t.Fatalf("accepted install: %v", err)
	}
	if !slices.Equal(b.installs, []plugins.InstallRequest{{Ref: pluginRef, Commit: pluginCommit, Digest: pluginDigest}}) || !slices.Equal(b.actors, []string{pluginAdmin}) {
		t.Fatalf("installs %v by %v", b.installs, b.actors)
	}
	for _, want := range []string{"Installed plugin broker-analysis", "broker-report: ok", "broker-cloud: attention — 401 Unauthorized", "Strumenti → Connettori"} {
		if !strings.Contains(res.Preview, want) {
			t.Errorf("report misses %q:\n%s", want, res.Preview)
		}
	}
}

// A plugin the review cannot ask about needs no card: an installed one (the install answers how
// to upgrade), anything but install and remove, and a malformed call. A card the backend cut
// short cannot be shown, so it refuses the call rather than park a card with nothing on it.
func TestPluginReviewNeedsNothingItCannotAsk(t *testing.T) {
	t.Parallel()
	b := newFakePluginBackend()
	b.records["broker-analysis"] = plugins.Record{Name: "broker-analysis", Version: "0.1.1", Ref: pluginRef, Commit: pluginCommit}
	tool := pluginTool(b)
	for _, args := range []string{
		pluginProposal,
		`{"action":"remove","name":"not-installed"}`,
		`{"action":"upgrade","name":"broker-analysis"}`,
		`{"action":"show","ref":"` + pluginRef + `"}`,
		`{"action":`,
	} {
		if review := reviewPlugin(t, tool, pluginAdmin, args); review.Needed {
			t.Errorf("%s: review = %+v, want none", args, review)
		}
	}
	if b.reviews != 0 {
		t.Errorf("an installed plugin was fetched %d times to learn it needs no card", b.reviews)
	}

	b = newFakePluginBackend()
	for i := range 10 {
		b.review.Connectors = append(b.review.Connectors, plugins.Connector{Name: "c" + strings.Repeat("x", i), Placement: plugins.PlacementBox,
			Command: strings.Repeat("u", 120), Args: []string{strings.Repeat("a", 120), strings.Repeat("b", 120), strings.Repeat("c", 120)}})
	}
	ctx := identityctx.WithIdentityID(ctxWith(t, pluginSession, pluginCallID), pluginAdmin)
	if _, err := pluginTool(b).ReviewCall(ctx, json.RawMessage(pluginProposal)); err == nil || !strings.Contains(err.Error(), "Strumenti → Pacchetti") {
		t.Fatalf("a card cut short: err = %v, want a refusal pointing to the cockpit", err)
	}
	b.reviewErr = errors.New("fetch broker-analysis: exit status 128")
	if _, err := pluginTool(b).ReviewCall(ctx, json.RawMessage(pluginProposal)); !errors.Is(err, b.reviewErr) {
		t.Fatalf("a review failure: err = %v", err)
	}
}

// The removal card and its accept are bound to the commit installed at review time: a reinstall
// at another commit since makes the accept run nothing.
func TestPluginRemoveReviewBindsTheInstalledCommit(t *testing.T) {
	t.Parallel()
	b := newFakePluginBackend()
	rec := plugins.Record{Name: "broker-analysis", Ref: pluginRef, Commit: pluginCommit, Version: "0.1.1",
		Skills: []plugins.SkillEntry{{Name: "broker-report"}}, Connectors: []string{"broker-analysis"}}
	b.records[rec.Name] = rec
	tool := pluginTool(b)
	review := reviewPlugin(t, tool, pluginAdmin, `{"action":"remove","name":" broker-analysis ","delete_data":true,"commit":"`+pluginCommitB+`"}`)

	digest := sha("remove", "broker-analysis", pluginCommit, "true")
	question, err := plugins.RemovalQuestion(rec, true, digest)
	if err != nil {
		t.Fatal(err)
	}
	if !review.Needed || review.Question != question || review.Presentation.Key != approvaltext.PluginRemoveKey ||
		review.Presentation.Params["data"] != "deleted in your box" || review.Presentation.Params["digest"] != digest {
		t.Fatalf("review = %+v, want the removal card of %s", review, digest)
	}
	if want := map[string]any{"action": "remove", "name": "broker-analysis", "commit": pluginCommit, "delete_data": true}; !maps.Equal(decoded(t, review.ExecuteArgs), want) {
		t.Errorf("ExecuteArgs = %s, want %v", review.ExecuteArgs, want)
	}
	if review.RanNote != "at commit "+pluginCommit {
		t.Errorf("ran note %q, want the installed commit the card named", review.RanNote)
	}

	reinstalled := rec
	reinstalled.Commit = pluginCommitB
	b.records[rec.Name] = reinstalled
	_, err = executePlugin(t, tool, pluginAdmin, acceptPlugin(review), review.ExecuteArgs)
	if err == nil || !strings.Contains(err.Error(), pluginCommitB) || !strings.Contains(err.Error(), "it was not run") {
		t.Fatalf("accept after a reinstall: err = %v, want a refusal naming the new commit", err)
	}
	if len(b.removes) != 0 {
		t.Fatalf("an accept for one install removed another: %v", b.removes)
	}

	b.records[rec.Name] = rec
	res, err := executePlugin(t, tool, pluginAdmin, acceptPlugin(review), review.ExecuteArgs)
	if err != nil {
		t.Fatalf("accepted removal: %v", err)
	}
	if !slices.Equal(b.removes, []string{"broker-analysis data=true"}) || !slices.Equal(b.actors, []string{pluginAdmin}) {
		t.Fatalf("removes %v by %v", b.removes, b.actors)
	}
	for _, want := range []string{"Removed plugin broker-analysis", "deleted", "broker-report: skipped — changed since install"} {
		if !strings.Contains(res.Preview, want) {
			t.Errorf("report misses %q:\n%s", want, res.Preview)
		}
	}
}

// Without the operator's accept of exactly this call an install or a removal is refused and the
// backend never sees it: no accept, an accept of other arguments, a commit and digest the model
// wrote itself, an accept read by a delegated dispatch.
func TestUnauthorizedInstallIsRefused(t *testing.T) {
	t.Parallel()
	b := newFakePluginBackend()
	b.records["installed"] = plugins.Record{Name: "installed", Ref: "example-org/other-plugins/installed", Commit: pluginCommit}
	tool := pluginTool(b)
	review := reviewPlugin(t, tool, pluginAdmin, pluginProposal)
	pinned := review.ExecuteArgs
	other := json.RawMessage(`{"action":"install","ref":"` + pluginRef + `","commit":"` + pluginCommitB + `","digest":"` + pluginDigest + `"}`)
	removal := json.RawMessage(`{"action":"remove","name":"installed","commit":"` + pluginCommit + `","delete_data":false}`)
	ctx := identityctx.WithIdentityID(ctxWith(t, pluginSession, pluginCallID), pluginAdmin)

	for name, run := range map[string]func() (ToolResult, error){
		"no accept":              func() (ToolResult, error) { return tool.Execute(ctx, pinned) },
		"model-written pin":      func() (ToolResult, error) { return tool.Execute(ctx, other) },
		"accept of another call": func() (ToolResult, error) { return executePlugin(t, tool, pluginAdmin, acceptPlugin(review), other) },
		"delegated dispatch": func() (ToolResult, error) {
			return tool.Execute(WithDelegatedDispatch(WithApprovedCalls(ctx, []ApprovedCall{acceptPlugin(review)})), pinned)
		},
		"removal with no accept": func() (ToolResult, error) { return tool.Execute(ctx, removal) },
	} {
		_, err := run()
		var refused *OperatorRequiredError
		if !errors.As(err, &refused) || refused.Tool != "plugin_pack" {
			t.Errorf("%s: err = %v, want the operator-required refusal", name, err)
		}
	}
	if len(b.installs) != 0 || len(b.removes) != 0 {
		t.Fatalf("an unauthorized call reached the backend: installs %v, removes %v", b.installs, b.removes)
	}
}

// The accept does not make a member an operator: only an identity that may administer plugins
// runs one, at execution, whoever accepted. An accept by a member counts for nothing either, as
// the retired resume hook ruled. A member's call gets no card, which could never run.
func TestNonOperatorAcceptStillRefused(t *testing.T) {
	t.Parallel()
	b := newFakePluginBackend()
	tool := pluginTool(b)
	review := reviewPlugin(t, tool, pluginAdmin, pluginProposal)

	if _, err := executePlugin(t, tool, "member-1", acceptPlugin(review), review.ExecuteArgs); err == nil || !strings.Contains(err.Error(), "Strumenti → Pacchetti") {
		t.Fatalf("a member's accepted call: err = %v, want the operator refusal", err)
	}
	for _, operator := range []string{"member-1", ""} {
		accept := acceptPlugin(review)
		accept.OperatorID = operator
		if _, err := executePlugin(t, tool, pluginAdmin, accept, review.ExecuteArgs); err == nil || !strings.Contains(err.Error(), "Strumenti → Pacchetti") {
			t.Fatalf("an accept by %q: err = %v, want the operator refusal", operator, err)
		}
	}
	if len(b.installs) != 0 {
		t.Fatalf("a non-operator's accept installed: %v", b.installs)
	}

	reviews := b.reviews
	if member := reviewPlugin(t, tool, "member-1", pluginProposal); member.Needed || b.reviews != reviews {
		t.Fatalf("a member's call was reviewed (%+v, %d reviews), want no card", member, b.reviews-reviews)
	}
}

// A plugin of the same name installed from another repository would make the backend refuse the
// install after the accept, so the call is refused before a card is shown, saying which one holds
// the name.
func TestPluginReviewRefusesANameAnotherPluginHolds(t *testing.T) {
	t.Parallel()
	b := newFakePluginBackend()
	b.records["broker-analysis"] = plugins.Record{Name: "broker-analysis", Version: "2.0.0", Ref: "example-org/other-plugins/broker-analysis", Commit: pluginCommitB}
	ctx := identityctx.WithIdentityID(ctxWith(t, pluginSession, pluginCallID), pluginAdmin)
	_, err := pluginTool(b).ReviewCall(ctx, json.RawMessage(pluginProposal))
	if err == nil || !strings.Contains(err.Error(), "example-org/other-plugins/broker-analysis") || !strings.Contains(err.Error(), "action=remove name=broker-analysis") {
		t.Fatalf("err = %v, want a refusal naming the plugin that holds the name", err)
	}
}

// When the repository's plugin turns out to hold an installed plugin's name, the review tells
// the cases apart by where the fetch found the plugin, never by how the ref was written: the
// installed plugin gets the upgrade hint, another plugin of the same repository is refused as
// exactly that, and an install recorded without its path says it cannot tell which one it is.
func TestPluginReviewOfTheSameRepositoryTellsTheTwoCasesApart(t *testing.T) {
	t.Parallel()
	const repo = "chetto1983/broker-analysis-mcp"
	hint := []string{"Plugin broker-analysis is already installed at 0.1.1 (" + pluginCommit + ")", "plugin_pack action=upgrade name=broker-analysis"}
	another := []string{"another plugin of the same repository", "plugin_pack action=remove name=broker-analysis"}
	ctx := identityctx.WithIdentityID(ctxWith(t, pluginSession, pluginCallID), pluginAdmin)
	for _, tc := range []struct {
		name, installed, ref, resolved string
		want, not                      []string
	}{
		{"the installed plugin, named without its path", pluginRef, "Chetto1983/broker-analysis-mcp", "broker-analysis", hint, another},
		{"another plugin, named without its path", pluginRef, repo, "elsewhere", another, []string{"action=upgrade"}},
		{"another plugin, named by its path", pluginRef, repo + "/other", "other", another, []string{"action=upgrade"}},
		{"recorded without a path, named by another", repo, repo + "/other", "other",
			[]string{"cannot tell", "action=upgrade name=broker-analysis", "action=remove name=broker-analysis"}, nil},
	} {
		b := newFakePluginBackend()
		b.review.Directory = tc.resolved
		b.records["broker-analysis"] = plugins.Record{Name: "broker-analysis", Version: "0.1.1", Ref: tc.installed, Commit: pluginCommit}
		_, err := pluginTool(b).ReviewCall(ctx, json.RawMessage(`{"action":"install","ref":"`+tc.ref+`"}`))
		if err == nil {
			t.Errorf("%s: no refusal", tc.name)
			continue
		}
		for _, w := range tc.want {
			if !strings.Contains(err.Error(), w) {
				t.Errorf("%s: err = %v, want it to say %q", tc.name, err, w)
			}
		}
		for _, w := range tc.not {
			if strings.Contains(err.Error(), w) {
				t.Errorf("%s: err = %v, must not say %q", tc.name, err, w)
			}
		}
	}
}
