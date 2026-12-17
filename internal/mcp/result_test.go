package mcp

import (
	"errors"
	"reflect"
	"testing"

	sdkmcp "github.com/modelcontextprotocol/go-sdk/mcp"
)

func TestDecodeToolPayload_ConcatenatesTextParts(t *testing.T) {
	result := &sdkmcp.CallToolResult{
		Content: []sdkmcp.Content{
			&sdkmcp.TextContent{Text: "hello\n"},
			&sdkmcp.TextContent{Text: "world\n"},
		},
	}
	payload, isError := DecodeToolPayload(result)
	if payload.Text != "hello\nworld" {
		t.Fatalf("text = %q, want concatenated+right-trimmed", payload.Text)
	}
	if isError {
		t.Fatal("isError = true, want false")
	}
}

func TestDecodeToolPayload_SkipsNonTextContent(t *testing.T) {
	result := &sdkmcp.CallToolResult{
		Content: []sdkmcp.Content{
			&sdkmcp.TextContent{Text: "kept"},
			&sdkmcp.ImageContent{Data: []byte("binary"), MIMEType: "image/png"},
		},
	}
	payload, _ := DecodeToolPayload(result)
	if payload.Text != "kept" {
		t.Fatalf("text = %q, want non-text content skipped, not stringified", payload.Text)
	}
}

func TestDecodeToolPayload_IsErrorTruePropagates(t *testing.T) {
	result := &sdkmcp.CallToolResult{
		Content: []sdkmcp.Content{&sdkmcp.TextContent{Text: "boom"}},
		IsError: true,
	}
	_, isError := DecodeToolPayload(result)
	if !isError {
		t.Fatal("IsError:true on the wire must propagate as isError=true")
	}
}

func TestDecodeToolPayload_StructuredContentExplicitFailureEscalates(t *testing.T) {
	result := &sdkmcp.CallToolResult{
		Content:           []sdkmcp.Content{&sdkmcp.TextContent{Text: "ok"}},
		StructuredContent: map[string]any{"success": false},
		IsError:           false,
	}
	_, isError := DecodeToolPayload(result)
	if !isError {
		t.Fatal("StructuredContent success:false must escalate isError to true even though IsError=false on the wire")
	}
}

func TestDecodeToolPayload_TextJSONExplicitFailureEscalates(t *testing.T) {
	result := &sdkmcp.CallToolResult{
		Content: []sdkmcp.Content{&sdkmcp.TextContent{Text: `{"success": false, "reason": "not found"}`}},
		IsError: false,
	}
	_, isError := DecodeToolPayload(result)
	if !isError {
		t.Fatal("a text body that is itself JSON {success:false} must escalate isError to true")
	}
}

func TestDecodeToolPayload_NilResultIsSafe(t *testing.T) {
	payload, isError := DecodeToolPayload(nil)
	if !reflect.DeepEqual(payload, ToolPayload{}) || isError {
		t.Fatalf("DecodeToolPayload(nil) = (%#v, %v), want the zero payload and false", payload, isError)
	}
}

// TestDecodeToolCallError_WhatsAppDictModelTranslation pins the exact WhatsApp
// FastMCP/Pydantic translation the pre-SDK chain produced, now reached through the
// exported DecodeToolCallError.
func TestDecodeToolCallError_WhatsAppDictModelTranslation(t *testing.T) {
	raw := "1 validation error for DictModel\nchat\n  Input should be a valid dictionary [type=dict_type, input_value=None, input_type=NoneType]"
	err := DecodeToolCallError("whatsapp", "get_chat", raw)
	if err.Outcome != ToolOutcomeRejected {
		t.Fatalf("Outcome = %q, want rejected", err.Outcome)
	}
	if err.Code != "not_found" {
		t.Fatalf("Code = %q, want not_found", err.Code)
	}
	if err.Effect != ToolEffectNone {
		t.Fatalf("Effect = %q, want none", err.Effect)
	}
	if err.Message != "WhatsApp chat not found" {
		t.Fatalf("Message = %q, want WhatsApp chat not found", err.Message)
	}
}

// TestDecodeToolCallError_MatchesToolCallErrorType pins the exact assertion
// llm_agent_retry.go:181 makes: `var toolCallErr *mcp.ToolCallError;
// errors.As(err, &toolCallErr)` — HARN-01..09's retry/idempotency-effect
// decisions depend on this still matching post-swap.
func TestDecodeToolCallError_MatchesToolCallErrorType(t *testing.T) {
	err := error(DecodeToolCallError("memory", "memory_upsert_fact", "boom"))
	if _, ok := errors.AsType[*ToolCallError](err); !ok {
		t.Fatal("errors.As(err, &toolCallErr) must match *mcp.ToolCallError")
	}
}

func TestDecodeToolPayload_KeepsEveryFileBlock(t *testing.T) {
	size := int64(8)
	link := &sdkmcp.ResourceLink{URI: "attachment://stash/abc", Name: "invoice.pdf", MIMEType: "application/pdf", Size: &size}
	result := &sdkmcp.CallToolResult{Content: []sdkmcp.Content{
		&sdkmcp.TextContent{Text: `{"attachmentId":"abc"}`},
		&sdkmcp.ImageContent{Data: []byte("png-bytes"), MIMEType: "image/png"},
		&sdkmcp.ImageContent{MIMEType: "image/png"},
		&sdkmcp.AudioContent{Data: []byte("ogg-bytes"), MIMEType: "audio/ogg"},
		&sdkmcp.AudioContent{MIMEType: "audio/ogg"},
		&sdkmcp.EmbeddedResource{Resource: &sdkmcp.ResourceContents{URI: "file:///tmp/report.pdf", MIMEType: "application/pdf", Blob: []byte("%PDF")}},
		&sdkmcp.EmbeddedResource{Resource: &sdkmcp.ResourceContents{URI: "notes://today/notes.md", MIMEType: "text/markdown", Text: "# hi"}},
		&sdkmcp.EmbeddedResource{Resource: &sdkmcp.ResourceContents{URI: "empty://x"}},
		link,
	}}

	payload, isError := DecodeToolPayload(result)

	if isError {
		t.Fatal("a result carrying files is not an error")
	}
	if payload.Text != `{"attachmentId":"abc"}` {
		t.Fatalf("Text = %q, want the text block alone", payload.Text)
	}
	want := []FilePart{
		{MIMEType: "image/png", Data: []byte("png-bytes")},
		{MIMEType: "audio/ogg", Data: []byte("ogg-bytes")},
		{Name: "report.pdf", MIMEType: "application/pdf", Data: []byte("%PDF")},
		{Name: "notes.md", MIMEType: "text/markdown", Data: []byte("# hi")},
	}
	if !reflect.DeepEqual(payload.Files, want) {
		t.Fatalf("Files = %#v, want %#v", payload.Files, want)
	}
	if len(payload.Links) != 1 || payload.Links[0] != link {
		t.Fatalf("Links = %#v, want the one link", payload.Links)
	}
}
