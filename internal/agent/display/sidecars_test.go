package display

import (
	"strings"
	"testing"
)

func whatsappInput(tool, result string) PreviewInput {
	return PreviewInput{ToolCallID: "wa-1", ToolName: "wa__" + tool, ResultPreview: result,
		TrustedMCP: &TrustedMCP{Recipe: "recipe:whatsapp", Tool: tool}}
}

// A conversation from before the PIM's retirement replays its calendar reads as raw cards: the
// marker reader refuses the retired recipe, and the normalizer has no table for it either.
func TestARetiredCalendarReadRendersNoTable(t *testing.T) {
	in := PreviewInput{ToolCallID: "cal-1", ToolName: "pim__get_emails", Arguments: `{"accountId":"a1"}`,
		ResultPreview: `{"emails":[]}`, TrustedMCP: &TrustedMCP{Recipe: "recipe:calendar", Tool: "get_emails"}}
	if p, ok := NormalizeToolPreview(in, NewRegistry()); ok {
		t.Fatalf("retired calendar read promoted: %+v", p)
	}
}

func TestSidecarReadShapes(t *testing.T) {
	cases := []struct {
		name          string
		in            PreviewInput
		columns, rows int
	}{
		{"whatsapp chats", whatsappInput("list_chats", `[{"jid":"123@s.whatsapp.net","name":"Ada","is_group":false,"last_message_time":"2026-09-28T10:00:00","last_message":"Hello"}]`), 4, 1},
		{"whatsapp contacts", whatsappInput("search_contacts", `[{"jid":"123@s.whatsapp.net","name":"Ada","phone_number":"123"}]`), 3, 1},
		{"whatsapp messages", whatsappInput("list_messages", `[{"id":"m1","timestamp":"2026-09-28T10:00:00","sender_display":"Ada (123)","chat_jid":"123@s.whatsapp.net","content":"Hello"}]`), 4, 1},
		{"whatsapp one chat", whatsappInput("get_chat", `{"jid":"123@s.whatsapp.net","name":"Ada","is_group":false,"last_message_time":null,"last_message":null}`), 4, 1},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			p, ok := NormalizeToolPreview(tc.in, NewRegistry())
			if !ok || p.Type != KindTable || p.Table == nil || len(p.Table.Columns) != tc.columns || len(p.Table.Rows) != tc.rows || p.ToolCallID != tc.in.ToolCallID {
				t.Fatalf("projection = %+v, ok=%v", p, ok)
			}
		})
	}
}

func TestSidecarReadsStayWithinTrustedShape(t *testing.T) {
	cases := []PreviewInput{
		whatsappInput("send_message", `[{"jid":"123@s.whatsapp.net"}]`),
		whatsappInput("download_media", `{"path":"/container/audio.ogg"}`),
		whatsappInput("get_media_data", `{"path":"/container/audio.ogg"}`),
		whatsappInput("get_message_context", `{"message":{},"before":[],"after":[]}`),
		whatsappInput("list_chats", `[{"name":"Missing JID"}]`),
	}
	for _, in := range cases {
		if p, ok := NormalizeToolPreview(in, NewRegistry()); ok {
			t.Fatalf("%s/%s promoted: %+v", in.TrustedMCP.Recipe, in.TrustedMCP.Tool, p)
		}
	}
	changed := whatsappInput("list_chats", `[]`)
	changed.TrustedMCP = nil
	if p, ok := NormalizeToolPreview(changed, NewRegistry()); ok {
		t.Fatalf("untrusted read promoted: %+v", p)
	}
	oversized := whatsappInput("list_chats", `[]`+strings.Repeat(" ", 70*1024))
	if p, ok := NormalizeToolPreview(oversized, NewRegistry()); ok {
		t.Fatalf("oversized read promoted: %+v", p)
	}
}
