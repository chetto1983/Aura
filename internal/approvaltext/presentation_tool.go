package approvaltext

import (
	"encoding/json"
	"errors"
	"strings"

	"github.com/chetto1983/aura/internal/utf8cut"
)

// ToolApprovalType is the resume-context type of a call the host parked for the operator. Only
// the runner writes it, from the parked call it holds, so a context of this type carries the
// host's own card and FromContext trusts it as stored.
const ToolApprovalType = "tool_approval"

// maxBriefRunes bounds Brief, the short "what" the model and the record read beside the tool.
const maxBriefRunes = 120

var errInvalidToolApproval = errors.New("approvaltext: a tool approval needs a tool and a valid card")

// ToolApprovalContext is the resume context of a parked call: its type, its tool and its card.
func ToolApprovalContext(tool string, p Presentation) (json.RawMessage, error) {
	if tool == "" || !Valid(p) {
		return nil, errInvalidToolApproval
	}
	return json.Marshal(struct {
		Type         string       `json:"type"`
		Tool         string       `json:"tool"`
		Presentation Presentation `json:"approval_presentation"`
	}{ToolApprovalType, tool, p})
}

// IsToolApproval reports whether a resume context has the tool_approval type, read by its exact
// key as the database trigger reads it.
func IsToolApproval(raw json.RawMessage) bool {
	var fields map[string]json.RawMessage
	if json.Unmarshal(raw, &fields) != nil {
		return false
	}
	return RootString(fields, "type") == ToolApprovalType
}

// CardArgs is the arguments a gateway card showed, one "name: value" per line, writeOnly values
// already masked, then the card's own lines for what its fitting cut, read from the tool_approval
// context the runner stored. It is "" for a call with no arguments, any other card, or a context
// that is not the runner's.
func CardArgs(raw json.RawMessage) string {
	p, ok := FromContext(raw)
	if !ok || p.Key != GatewayKey || p.Params["args"] == noArgs {
		return ""
	}
	return p.Params["args"] + omittedLines(p.Params)
}

// Brief is a card's short "what": the gateway's arguments on one line and its target, the shell's
// first command line and directory, the plugin, or the task to cancel. It is "" for any other card.
func Brief(p Presentation) string {
	if !Valid(p) {
		return ""
	}
	var brief string
	switch p.Key {
	case GatewayKey:
		brief = "(args: " + strings.NewReplacer("\n"+continuationIndent, " ", "\n", "; ").Replace(p.Params["args"]) + ")"
		if target := p.Params["target"]; target != "" {
			brief += " on " + target
		}
	case ShellKey:
		first, _, _ := strings.Cut(p.Params["command"], "\n")
		brief = "`" + first + "` in " + p.Params["cwd"]
	case PluginInstallKey, PluginRemoveKey:
		brief = "plugin " + p.Params["plugin"]
	case TaskCancelKey:
		brief = "cancel of task " + p.Params["task"]
	case ScheduledConsentKey:
		brief = "scheduled agent_job: " + p.Params["goal"]
	}
	return utf8cut.EllipsizeRunes(brief, maxBriefRunes)
}
