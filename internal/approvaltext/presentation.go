// Package approvaltext owns locale-neutral presentation metadata for recognized approval
// prompts. The canonical question remains the consent payload; the card is a bounded,
// non-authoritative semantic view the runner writes beside a parked call, so renderers never
// trust presentation data relayed by the model.
package approvaltext

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strings"
	"unicode/utf8"
)

const (
	contextField = "approval_presentation"
	// GatewayKey identifies a mutating gateway-tool approval.
	GatewayKey = "approval.gateway.mutation"
	// ShellKey identifies a destructive shell command approval.
	ShellKey = "approval.shell.command"
	// PluginInstallKey identifies a plugin install approval.
	PluginInstallKey = "approval.plugin.install"
	// PluginRemoveKey identifies a plugin removal approval.
	PluginRemoveKey = "approval.plugin.remove"
	// TaskCancelKey identifies an approval to cancel a task another conversation, the CLI or the
	// cockpit scheduled.
	TaskCancelKey = "approval.task.cancel"
	// ScheduledConsentKey identifies the card that creates a scheduled agent_job with the consent
	// its operator approves.
	ScheduledConsentKey = "approval.scheduled.consent"
	// MCPRemoveKey identifies the mcp_server tool's approval to remove an MCP server.
	MCPRemoveKey = "approval.mcp.remove"

	maxShortParamBytes = 256
	maxShellParamBytes = 1024
	maxCommandBytes    = 8192
	// maxTargetBytes holds the gateway's 120-rune target at four bytes a rune.
	maxTargetBytes = 512
)

// Presentation is persisted inside resume_context beside the canonical question. Key is stable
// API; Params contain data only, never prose or instructions. Message says the call is a message
// that leaves (gateway.MessageFields): Telegram, which reads the pause and not the record, then
// answers it with "Invia"; its "kind" param is the server's (tools.Spec.MessageKind). A card stored before the field existed is not one.
type Presentation struct {
	Key     string            `json:"key"`
	Params  map[string]string `json:"params"`
	Message bool              `json:"message,omitempty"`
}

// WithoutPresentation removes the card a model or a tool put in a resume context: only the runner
// writes a card, on a tool_approval context (ToolApprovalContext).
func WithoutPresentation(raw json.RawMessage) (json.RawMessage, error) {
	fields := make(map[string]json.RawMessage)
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) > 0 && !bytes.Equal(trimmed, []byte("null")) {
		if err := json.Unmarshal(trimmed, &fields); err != nil || fields == nil {
			return nil, fmt.Errorf("approval presentation context must be a JSON object")
		}
	}
	delete(fields, contextField)
	out, err := json.Marshal(fields)
	if err != nil {
		return nil, fmt.Errorf("marshal approval presentation context: %w", err)
	}
	return out, nil
}

// FromContext returns the card a tool_approval context stores, when it is valid. The runner writes
// it from the parked call and strips that type from every model context, so it is the only card a
// surface trusts. Any other context, a card stored before its key was retired included, renders
// its canonical question.
func FromContext(raw json.RawMessage) (Presentation, bool) {
	var fields map[string]json.RawMessage
	if json.Unmarshal(raw, &fields) != nil || RootString(fields, "type") != ToolApprovalType {
		return Presentation{}, false
	}
	var p Presentation
	if json.Unmarshal(fields[contextField], &p) != nil || !Valid(p) {
		return Presentation{}, false
	}
	return p, true
}

// RootString reads a root string field of a resume context by its exact key, as Postgres's ->>
// reads it: "" when the field is absent, empty or not a string. Every reader of a resume
// context goes through it, because a struct tag would also match "TYPE" or "Tool_Call_ID", a
// spelling the model can write and the runner's stamp never sees.
func RootString(fields map[string]json.RawMessage, name string) string {
	var value string
	_ = json.Unmarshal(fields[name], &value)
	return value
}

// Valid reports whether every surface would render the card: a known key, its required params,
// no unknown param, and each value bounded, valid UTF-8 and free of NUL.
func Valid(p Presentation) bool {
	if p.Params == nil {
		return false
	}
	var limits map[string]int
	switch p.Key {
	case GatewayKey:
		limits = map[string]int{
			"tool": maxShortParamBytes, "risk": maxShortParamBytes, "args": MaxGatewayArgsBytes,
			"omitted": maxShortParamBytes, "omitted_args": maxShortParamBytes, "target": maxTargetBytes,
			"kind": maxShortParamBytes, filesParam: maxFilesParamBytes,
		}
	case ShellKey:
		limits = map[string]int{
			"cwd": maxShellParamBytes, "command": maxCommandBytes, "digest": maxShortParamBytes,
			"env": maxShellParamBytes, "background": maxShortParamBytes, "timeout_ms": maxShortParamBytes,
		}
	case PluginInstallKey, PluginRemoveKey, TaskCancelKey, ScheduledConsentKey, MCPRemoveKey:
		limits = cardLimits(p.Key)
	default:
		return false
	}
	for name, value := range p.Params {
		limit, known := limits[name]
		if !known || !utf8.ValidString(value) || len(value) > limit || strings.ContainsRune(value, 0) {
			return false
		}
	}
	for _, required := range requiredParams(p.Key) {
		if _, ok := p.Params[required]; !ok {
			return false
		}
	}
	return validFiles(p)
}

func requiredParams(key string) []string {
	switch key {
	case GatewayKey:
		return []string{"tool", "risk", "args"}
	case ShellKey:
		return []string{"cwd", "command", "digest"}
	case PluginInstallKey, PluginRemoveKey, TaskCancelKey, ScheduledConsentKey, MCPRemoveKey:
		return cardRequired(key)
	default:
		return nil
	}
}

// RenderItalian is the Telegram channel's fixed-Italian renderer, and whether its text shows the
// whole card. Browser surfaces use the same key/params through i18next. Fallback is the canonical
// consent question for legacy/unknown data. A gateway card longer than one Telegram message is
// cut to fit it: Telegram then offers no approval, because nobody can accept what they cannot see.
func RenderItalian(p Presentation, fallback string) (string, bool) {
	if !Valid(p) {
		return fallback, true
	}
	switch p.Key {
	case GatewayKey:
		return renderGatewayItalian(p)
	case ShellKey:
		//nolint:misspell // "comando" is the correct Italian noun, not English "commando".
		return fmt.Sprintf("Approva il comando shell_exec?\ndirectory: %s\ncomando:\n%s\nsha256: %s", p.Params["cwd"], p.Params["command"], p.Params["digest"]) +
			italianShellOptions(p.Params) +
			"\nL'approvazione vale per il testo di questo comando in questa directory, e per ciò a cui quel testo rimanda quando viene eseguito.", true
	case PluginInstallKey, PluginRemoveKey, TaskCancelKey, ScheduledConsentKey, MCPRemoveKey:
		return renderCardItalian(p), true
	default:
		return fallback, true
	}
}

func italianShellOptions(params map[string]string) string {
	var lines string
	if env := params["env"]; env != "" {
		lines += "\nvariabili d'ambiente: " + env
	}
	if params["background"] != "" {
		lines += "\nin background: sì"
	}
	if timeout := params["timeout_ms"]; timeout != "" {
		lines += "\ntimeout_ms: " + timeout
	}
	return lines
}
