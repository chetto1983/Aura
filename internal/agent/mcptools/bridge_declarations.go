package mcptools

import (
	"fmt"
	"log/slog"
	"slices"
	"strings"

	sdkmcp "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/chetto1983/aura/internal/agent/tools"
	"github.com/chetto1983/aura/internal/utf8cut"
)

// What an MCP server declares about a tool's arguments, in the tool's _meta. Only a Destructive
// tool's declaration is kept, and none changes the tool's tier.
const (
	recipientFieldsMetaKey = "recipient_fields"
	messageFieldsMetaKey   = "message_fields"
	messageUnlessMetaKey   = "message_unless"
)

// declareArguments reads both declarations into the spec, whose Destructive is already set.
func declareArguments(spec *tools.Spec, t *sdkmcp.Tool) {
	spec.RecipientFields = nil
	spec.DeclaresMessage, spec.MessageFields, spec.MessageUnless = false, nil, nil
	if spec.Destructive {
		spec.RecipientFields = recipientFields(t)
		spec.DeclaresMessage, spec.MessageFields, spec.MessageUnless = messageFields(t)
	}
}

// recipientFields are the argument fields a tool declares, in _meta.recipient_fields, as naming
// the people it sends to (docs/superpowers/specs/2026-12-03-gofer-send-recipients-design.md).
// Fields never make a tool outbound on their own. A value that is not a non-empty list of names
// declares nothing, so the tool stays Destructive with recipients no consent can bind, like any
// undeclared server's.
func recipientFields(t *sdkmcp.Tool) []string {
	fields, declared, ok := declaredNames(t, recipientFieldsMetaKey)
	if declared && (!ok || len(fields) == 0) {
		warnDeclaration(t, recipientFieldsMetaKey, "the tool's recipients stay unbound")
		return nil
	}
	return fields
}

// messageFields are the arguments a tool declares, in _meta.message_fields, as the text of the
// message it sends (docs/superpowers/specs/2026-12-22-edit-before-sending-design.md). An empty list
// is a message with no text of its own. unless names the boolean arguments that make a call no
// message. A value that is not a list of names, in either key, declares nothing: the card then
// keeps the words of any other call, which are never wrong.
func messageFields(t *sdkmcp.Tool) (message bool, fields, unless []string) {
	fields, declared, ok := declaredNames(t, messageFieldsMetaKey)
	if !declared {
		return false, nil, nil
	}
	if !ok {
		warnDeclaration(t, messageFieldsMetaKey, "its calls are not shown as messages")
		return false, nil, nil
	}
	unless, declared, ok = declaredNames(t, messageUnlessMetaKey)
	if declared && !ok {
		warnDeclaration(t, messageUnlessMetaKey, "its calls are not shown as messages")
		return false, nil, nil
	}
	return true, fields, unless
}

// declaredNames reads one key of _meta as a list of non-blank names, all or nothing.
func declaredNames(t *sdkmcp.Tool, key string) (names []string, declared, ok bool) {
	value, declared := t.Meta[key]
	list, ok := value.([]any)
	if !ok {
		return nil, declared, false
	}
	names = make([]string, 0, len(list))
	for _, item := range list {
		name, _ := item.(string)
		if strings.TrimSpace(name) == "" {
			return nil, true, false
		}
		names = append(names, name)
	}
	return names, true, true
}

func warnDeclaration(t *sdkmcp.Tool, key, consequence string) {
	slog.Warn("mcp tool "+key+" is not a list of field names; "+consequence,
		"tool", t.Name, key, utf8cut.ValidPrefix(fmt.Sprint(t.Meta[key]), maxMCPArgDescBytes))
}

// warnDeclarationsChanged reports what a reconnect changed.
func warnDeclarationsChanged(old, spec tools.Spec) {
	if !slices.Equal(old.RecipientFields, spec.RecipientFields) {
		slog.Warn("mcp tool recipient fields changed on reconnect",
			"tool", spec.Name,
			"old_recipient_fields", strings.Join(old.RecipientFields, ","),
			"new_recipient_fields", strings.Join(spec.RecipientFields, ","),
		)
	}
	if old.DeclaresMessage != spec.DeclaresMessage ||
		!slices.Equal(old.MessageFields, spec.MessageFields) || !slices.Equal(old.MessageUnless, spec.MessageUnless) {
		slog.Warn("mcp tool message declaration changed on reconnect",
			"tool", spec.Name,
			"old_message", old.DeclaresMessage,
			"new_message", spec.DeclaresMessage,
			"old_message_fields", strings.Join(old.MessageFields, ","),
			"new_message_fields", strings.Join(spec.MessageFields, ","),
			"old_message_unless", strings.Join(old.MessageUnless, ","),
			"new_message_unless", strings.Join(spec.MessageUnless, ","),
		)
	}
}
