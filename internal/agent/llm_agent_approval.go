package agent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"unicode/utf8"

	"github.com/chetto1983/aura/internal/agent/tools"
	"github.com/chetto1983/aura/internal/gateway"
	"github.com/chetto1983/aura/internal/identityctx"
	"github.com/chetto1983/aura/internal/llm"
	"github.com/chetto1983/aura/internal/scoring"
	"github.com/chetto1983/aura/internal/storedjson"
)

// approvalSourceGateway and approvalSourceTool are toolapprovals.SourceGateway and SourceTool,
// the values the Runner stores as they are.
const (
	approvalSourceGateway = "gateway"
	approvalSourceTool    = "tool"
)

// withheldCalls is pass 2 of pause detection: the calls the host parks before they run, in
// the model's order. One call has one card (spec decision 2), so the sources are asked in a
// fixed order and the first that parks a call owns it.
//
// Drafts and host review read the whole batch first. Their park drops the terminal
// text_response (D19), and only then does the gateway source read what is left, so whether a
// gated call parks never depends on where the draft sits in the batch (ruling P9). A batch
// that still carries the terminal is not the gateway's to park: it keeps today's
// terminal-exclusivity rejection (D14).
func (a *LlmAgent) withheldCalls(ctx context.Context, calls []llm.ToolCall) []pauseCall {
	withheld := make([]*pauseCall, len(calls))
	terminalDropped := false
	for i, call := range calls {
		if p, ok := a.withholdOutboundMessage(ctx, call); ok {
			withheld[i] = &p
		} else if p, ok := a.withholdHostReviewedCall(ctx, call); ok {
			withheld[i] = &p
		}
		terminalDropped = terminalDropped || withheld[i] != nil
	}
	if terminalDropped || !hasTerminal(calls) {
		// index counts the calls the park round keeps, which is CallIndex's frame.
		index := 0
		for i, call := range calls {
			if call.Function.Name == terminalTool {
				continue
			}
			if withheld[i] == nil {
				if p, ok := a.withholdForApproval(ctx, call, index); ok {
					withheld[i] = &p
				}
			}
			index++
		}
	}
	var out []pauseCall
	for _, p := range withheld {
		if p != nil {
			out = append(out, *p)
		}
	}
	return out
}

func hasTerminal(calls []llm.ToolCall) bool {
	for _, call := range calls {
		if call.Function.Name == terminalTool {
			return true
		}
	}
	return false
}

// withholdForApproval parks a call that needs the operator, so the host shows its own card and
// the model never relays one. index is the call's position in the park round's assistant
// message.
//
// It needs the switch, a person on this turn, an identity, and a tool whose schema the model
// has read: a deferred tool called unloaded is refused at dispatch, never parked. The gateway
// reads the call first, and a call it would refuse at dispatch (Review.Denied, L4) is left to
// that refusal, with no card that could never run. Two sources then park it (spec decision 2),
// the tool's own winning:
//   - the tool source (a tools.CallReviewer) parks on every profile, server_production included.
//     Its card borrows the gateway's scope options and subject when the gateway asks too, so an
//     ask policy still gives one card; otherwise it offers once, and "always" for the subject the
//     tool names (T12-C4), so no surface offers a free reply where a choice belongs;
//   - the gateway source is the gateway's reading (D7): a call a grant answers, and one the
//     production profile refuses, are not needed.
//
// A review error is not an approval either: its dispatch would deny or refuse it, so it is
// refused here with the error's own words, which carry the reason the model can act on (a
// describer's refusal, an invalid card, an unreachable box; ruling T8-Q1).
//
// Both reviews get the call's own context (AM-4), the one runTool hands the tool, so a session
// grant, the describer and the shell's tracked cwd see this conversation and this call id.
func (a *LlmAgent) withholdForApproval(ctx context.Context, call llm.ToolCall, index int) (pauseCall, bool) {
	if !a.parkApprovals || !gateway.HasResponder(ctx) || tools.IsDelegatedDispatch(ctx) || identityctx.IdentityID(ctx) == "" {
		return pauseCall{}, false
	}
	name := call.Function.Name
	// ask_user is the approval primitive and never reaches the gateway (execTool).
	if name == askUserToolName || a.isDeferredUnloaded(name) {
		return pauseCall{}, false
	}
	tool, ok := a.registry.Get(name)
	if !ok {
		return pauseCall{}, false
	}
	spec := tool.Spec()
	raw := json.RawMessage(call.Function.Arguments)
	reviewCtx := tools.WithOriginConversationID(
		tools.WithToolCallContext(ctx, a.sessionID, call.ID, a.runDir, a.previewCap), a.originConversationID)
	key := gateway.ReservationKey{ConversationID: a.ledgerConvID, RequestID: tools.RequestIDFromContext(ctx), ToolCallID: call.ID}
	describer, _ := tool.(tools.ApprovalDescriber)
	review, err := a.gateway.Review(reviewCtx, spec, raw, key, describer)
	if err != nil {
		return a.refuseUnreviewed(call, err)
	}
	// A call the gateway would refuse at its dispatch is not shown a card, and the tool does not
	// route a box to review it (L4).
	if review.Denied {
		return pauseCall{}, false
	}
	var own tools.CallReview
	if reviewer, ok := tool.(tools.CallReviewer); ok {
		if own, err = reviewer.ReviewCall(reviewCtx, raw); err != nil {
			return a.refuseUnreviewed(call, err)
		}
	}
	approval := &ParkedApproval{ToolName: spec.Name, CallIndex: index}
	if review.Needed {
		approval.SubjectTool, approval.SubjectAction = review.SubjectTool, review.SubjectAction
	}
	question, priority := review.Question, tools.ApprovalPriority(review.Tier)
	switch {
	case own.Needed:
		approval.Source, approval.ExecuteArgs, approval.Presentation = approvalSourceTool, own.ExecuteArgs, own.Presentation
		approval.Binding, approval.RanNote = own.Binding, own.RanNote
		question, priority = own.Question, tools.ApprovalPriority(scoring.Destructive)
		if !review.Needed {
			var standing bool
			review.Options, standing = a.gateway.ToolCardOptions(reviewCtx, spec, raw, own.StandingAction)
			if standing {
				approval.SubjectTool, approval.SubjectAction = spec.Name, own.StandingAction
			}
		}
	case review.Needed && !own.Needed:
		approval.Source, approval.ExecuteArgs, approval.Presentation = approvalSourceGateway, raw, review.Presentation
	default:
		return pauseCall{}, false
	}
	approval.ExecuteArgs = append(json.RawMessage(nil), approval.ExecuteArgs...)
	approval.Fingerprint = tools.CallFingerprint(approval.ExecuteArgs)
	if reason := unparkableReason(call.ID, approval.ExecuteArgs, approval.SubjectAction); reason != "" {
		a.unparkable[call.ID] = unparkableRefusal(reason)
		return pauseCall{}, false
	}
	options := make([]tools.Option, len(review.Options))
	for i, o := range review.Options {
		options[i] = tools.Option{Label: o.Label, Value: o.Value}
	}
	return pauseCall{
		call: call,
		// No ResumeContext: it is streamed, and the Runner writes the tool_approval context
		// from Approval, which never is (D10).
		pause: &tools.ErrAwaitingUserInput{
			Question: question, Options: options, Kind: tools.KindApproval, Priority: priority, ToolCallID: call.ID,
		},
		originalToolName: spec.Name, originalArguments: call.Function.Arguments,
		approval: approval,
	}, true
}

// refuseUnreviewed answers a call whose review failed with the error's own words, before it is
// dispatched (T8-Q1).
func (a *LlmAgent) refuseUnreviewed(call llm.ToolCall, err error) (pauseCall, bool) {
	slog.Warn("agent: approval review failed; the call is refused", "tool", call.Function.Name, "tool_call_id", call.ID, "err", err)
	a.unparkable[call.ID] = reviewRefusal(err)
	return pauseCall{}, false
}

// recordFieldMaxRunes is the bound migration 0160 puts on tool_approvals.tool_call_id and
// grant_action. Postgres length() counts characters, so the check counts runes.
const recordFieldMaxRunes = 128

// unparkableReason names the CHECK of aura.tool_approvals the call's record would break, or "".
// Such a record would roll the whole park round back: the turn would error and show no card
// (T4-C1). The call is refused instead, at dispatch, before the gateway would refuse it as
// unparked. Arguments the record's jsonb column would store differently are refused too, whatever
// the source (storedArgsReason).
func unparkableReason(callID string, raw json.RawMessage, action string) string {
	var object map[string]json.RawMessage
	switch {
	case callID == "":
		return "the call has no id"
	case utf8.RuneCountInString(callID) > recordFieldMaxRunes:
		return "the call id is longer than 128 characters"
	case utf8.RuneCountInString(action) > recordFieldMaxRunes:
		return "the action is longer than 128 characters"
	case json.Unmarshal(raw, &object) != nil || object == nil:
		return "the arguments are not a JSON object"
	}
	return storedArgsReason(raw)
}

// maxArgsDepth is encoding/json's own nesting limit, which json.Unmarshal has already applied.
const maxArgsDepth = 10000

// storedArgsReason refuses arguments a jsonb round trip would read back as another call, or that
// jsonb cannot store (storedjson.Check). Two keys that differ only in letter case are refused in
// every object, a map's included: the check has no schema, so it cannot tell a struct, where Go
// reads them as one field and the last wins, from a map, where Go keeps them apart (task 14
// review, Important-1, and re-review 1, Minor-A). The reason tells the model how to write the call.
func storedArgsReason(raw json.RawMessage) string {
	var repeated *storedjson.RepeatedKeyError
	var unstorable *storedjson.UnstorableError
	switch err := storedjson.Check(raw, maxArgsDepth); {
	case err == nil:
		return ""
	case errors.As(err, &repeated) && repeated.Earlier == repeated.Later:
		return fmt.Sprintf("the arguments write the key %q twice: keep one and drop the other", repeated.Earlier)
	case errors.As(err, &repeated):
		return fmt.Sprintf("the arguments write %q and %q, which differ only in letter case and count as one key, "+
			"even inside a map: keep one and drop the other", repeated.Earlier, repeated.Later)
	case errors.As(err, &unstorable):
		return "the arguments hold " + unstorable.What + ", which cannot be stored: write the text without it"
	default:
		return "the arguments could not be read whole as one JSON object"
	}
}

func unparkableRefusal(reason string) tools.ToolResult {
	text := "Refused: this call cannot be held for the operator's approval (" + reason +
		"). Call it again with a shorter id, or with arguments that are one JSON object writing each key once."
	return tools.ToolResult{Preview: text, Bytes: len(text)}
}

// reviewRefusal is what the model reads for a call whose review failed: the error verbatim.
func reviewRefusal(err error) tools.ToolResult {
	text := "Refused before the operator was asked: " + err.Error()
	return tools.ToolResult{Preview: text, Bytes: len(text)}
}
