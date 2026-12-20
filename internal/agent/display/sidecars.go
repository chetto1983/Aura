package display

import (
	"bytes"
	"encoding/json"
	"strings"
)

// These field lists follow the pinned curated sidecar result builders, keyed by the
// sidecar's tool name. Only completed reads whose host marker, tool and result shape
// all match become tables. Views, details, attachments and writes keep their raw receipts.
type sidecarField struct {
	key, label string
	optional   bool
}

type sidecarSpec struct {
	title  string
	fields []sidecarField
	single bool
}

var whatsappReadSpecs = map[string]sidecarSpec{
	"list_chats":                 whatsappChatSpec(false),
	"get_contact_chats":          whatsappChatSpec(false),
	"get_chat":                   whatsappChatSpec(true),
	"get_direct_chat_by_contact": whatsappChatSpec(true),
	"list_messages":              whatsappMessageSpec(false),
	"get_last_interaction":       whatsappMessageSpec(true),
	"search_contacts":            whatsappContactSpec(false),
	"get_contact":                whatsappContactSpec(true),
}

func whatsappChatSpec(single bool) sidecarSpec {
	return sidecarSpec{title: "whatsapp_chats", single: single, fields: []sidecarField{
		{key: "jid", label: "Chat"}, {key: "name", label: "Name", optional: true},
		{key: "last_message_time", label: "Last active", optional: true}, {key: "last_message", label: "Last message", optional: true},
	}}
}

func whatsappMessageSpec(single bool) sidecarSpec {
	return sidecarSpec{title: "whatsapp_messages", single: single, fields: []sidecarField{
		{key: "timestamp", label: "When"}, {key: "sender_display", label: "Sender", optional: true},
		{key: "chat_jid", label: "Chat"}, {key: "content", label: "Message", optional: true},
	}}
}

func whatsappContactSpec(single bool) sidecarSpec {
	return sidecarSpec{title: "whatsapp_contacts", single: single, fields: []sidecarField{
		{key: "jid", label: "Contact"}, {key: "name", label: "Name", optional: true},
		{key: "phone_number", label: "Phone", optional: true},
	}}
}

func normalizeSidecarPreview(in PreviewInput) (Payload, bool) {
	marker := in.TrustedMCP
	if marker == nil || len(in.ResultPreview) > maxMemoryPreviewBytes || !strings.HasSuffix(in.ToolName, "__"+marker.Tool) {
		return Payload{}, false
	}
	spec, ok := whatsappReadSpecs[marker.Tool]
	if !ok {
		return Payload{}, false
	}
	var rawRows []json.RawMessage
	if spec.single {
		if !json.Valid([]byte(in.ResultPreview)) {
			return Payload{}, false
		}
		rawRows = []json.RawMessage{json.RawMessage(in.ResultPreview)}
	} else if json.Unmarshal([]byte(in.ResultPreview), &rawRows) != nil || rawRows == nil {
		return Payload{}, false
	}
	rows := make([][]string, 0, min(len(rawRows), maxMemoryRows))
	for _, raw := range rawRows[:min(len(rawRows), maxMemoryRows)] {
		var data map[string]json.RawMessage
		if json.Unmarshal(raw, &data) != nil || data == nil {
			return Payload{}, false
		}
		row := make([]string, 0, len(spec.fields))
		for _, field := range spec.fields {
			value, valid := sidecarCell(data[field.key], field)
			if !valid {
				return Payload{}, false
			}
			row = append(row, value)
		}
		rows = append(rows, row)
	}
	columns := make([]string, 0, len(spec.fields))
	for _, field := range spec.fields {
		columns = append(columns, field.label)
	}
	return Payload{Type: KindTable, ToolCallID: in.ToolCallID, Title: spec.title, Table: &Table{
		Columns: columns, Rows: rows, OmittedRows: max(0, len(rawRows)-len(rows)),
	}}, true
}

func sidecarCell(raw json.RawMessage, field sidecarField) (string, bool) {
	if len(raw) == 0 || bytes.Equal(bytes.TrimSpace(raw), []byte("null")) {
		return "", field.optional
	}
	var value string
	if json.Unmarshal(raw, &value) != nil || (!field.optional && value == "") {
		return "", false
	}
	return memoryCell(value), true
}
