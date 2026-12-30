package approvaltext

import (
	"encoding/json"
	"errors"
	"strconv"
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

// CardDetails is what a gateway card showed, read from the tool_approval context the runner stored:
// its target on a first line, which no label has to translate, then the arguments, one "name: value"
// per line, writeOnly values already masked, and the counts of what its fitting cut. The counts stay
// numbers so each reader says them in its own language. It is empty for a card with neither, any
// other card, or a context that is not the runner's.
func CardDetails(raw json.RawMessage) FittedArgs {
	p, ok := FromContext(raw)
	if !ok || p.Key != GatewayKey {
		return FittedArgs{}
	}
	args := p.Params["args"]
	if args == noArgs {
		args = ""
	}
	text := strings.Trim(p.Params["target"]+"\n"+args, "\n")
	return FittedArgs{Text: text, OmittedChars: paramCount(p.Params["omitted"]), OmittedArgs: paramCount(p.Params["omitted_args"])}
}

// paramCount reads a card's stored count; a missing or malformed one is no count.
func paramCount(param string) int {
	n, err := strconv.Atoi(param)
	if err != nil || n < 0 {
		return 0
	}
	return n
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
		if args := p.Params["args"]; args != "" {
			brief = "(args: " + strings.NewReplacer("\n"+continuationIndent, " ", "\n", "; ").Replace(args) + ") "
		}
		if target := p.Params["target"]; target != "" {
			brief += "on " + target
		}
		brief = strings.TrimSpace(brief)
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
