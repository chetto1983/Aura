package runner

import (
	"fmt"
	"strings"

	"github.com/chetto1983/aura/internal/agent"
	"github.com/chetto1983/aura/internal/agent/tools"
	"github.com/chetto1983/aura/internal/toolapprovals"
)

// The tool results a parked call reads when it does not run (D12). what is the card's
// approvaltext.Brief, which the record also stores.

func declinedText(tool, what, said string) string {
	text := "The operator declined " + parkedCall(tool, what) + ". Do not retry this call unless the operator asks again."
	if said = strings.TrimSpace(said); said != "" {
		text += "\nThe operator said: " + said
	}
	return text
}

func expiredText(tool, what string) string {
	return "The approval for " + parkedCall(tool, what) + " expired before the operator decided; it was not run. Do not retry it unless the operator asks."
}

// unknownText answers an accepted call that started and left no result: a crash or a cancel
// between its Start and its result (D4.1). A message says what the operator changed in it first, as
// its result would have.
func unknownText(rec toolapprovals.Record) string {
	call := "The approved call " + parkedCall(rec.ToolName, rec.Brief) + " was interrupted"
	if rec.MessageFields == nil {
		return call + "; its outcome is unknown. Check its effect before retrying it."
	}
	return agent.OperatorNote(rec.OperatorEdits) + call + ". " + tools.UnconfirmedMessage
}

// legacyText answers a pause of a retired challenge type (D15), whatever the operator chose.
const legacyText = "This approval came from an earlier version of Aura and was not carried over: the call was not run. Call the tool again if it is still needed."

// settledText is the answer closeParkedTurn gives a record that ends in to; cancelled and not_run
// are the only states both a pending and an accepted record can reach.
func settledText(to toolapprovals.Status, tool, what string) (string, error) {
	switch to {
	case toolapprovals.StatusCancelled:
		return "The request was cancelled before " + parkedCall(tool, what) + " ran; it was not run.", nil
	case toolapprovals.StatusNotRun:
		return parkedCall(tool, what) + " was not run: the conversation moved on before it could run. Call it again only if it is still needed.", nil
	default:
		return "", fmt.Errorf("close a parked turn as %s: not a state a call that has not run ends in", to)
	}
}

func parkedCall(tool, what string) string { return strings.TrimSpace(tool + " " + what) }
