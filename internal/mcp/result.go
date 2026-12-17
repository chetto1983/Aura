package mcp

import (
	"encoding/json"
	"strings"

	sdkmcp "github.com/modelcontextprotocol/go-sdk/mcp"
)

// result.go re-expresses the pre-SDK decodeToolResult chain (client.go:392-421,
// deleted in plan 45.1-03) against the SDK's typed CallToolResult. tool_methods.go
// (also deleted in 45.1-03) was the only caller of that chain. Two production sites
// decode a call's result now, both through here so the domain-outcome chain cannot be
// bypassed (RESEARCH Pitfall 1): bridge_supervisor.go's decodeResult, for every call an
// agent makes, and cmd/aura's callSessionPayload, for the CLI's own sessions.

// ToolPayload is one tools/call result decoded into what Aura actually consumes: the
// concatenated text the MODEL reads, the structured payload a VIEW reads (MCP Apps
// hands `structuredContent` to the rendered document in ui/notifications/tool-result),
// and the files and links the result carried.
//
// They are one result, so they are decoded together: a caller that needed only one of
// these would otherwise decode the result again, and the decodes would drift.
type ToolPayload struct {
	Text string
	// Structured is the server's structuredContent as raw JSON, nil when it sent
	// none. Raw rather than `any` because every consumer downstream of here
	// either forwards it verbatim or re-marshals it.
	Structured json.RawMessage
	// Files are the binary blocks the result carried inline: image, audio and
	// embedded resources. Links are its resource_links; the bridge reads each one
	// back on the calling session and appends it to Files (mcptools.resolveLinks)
	// before anything downstream sees the payload.
	Files []FilePart
	Links []*sdkmcp.ResourceLink
}

// DecodeToolPayload decodes an SDK tools/call result in one walk over its content blocks:
// the text blocks concatenate into Text, the image, audio and embedded-resource blocks
// become Files, and resource links become Links. Structured comes from the result's
// StructuredContent, which is not a content block. isError escalates from false to true
// when the structured content (or, failing that, the text re-parsed as JSON) carries an
// explicit domain failure (explicitDomainFailure, UNCHANGED) even though the server
// reported IsError:false: the false-negative case the pre-SDK chain also caught.
func DecodeToolPayload(result *sdkmcp.CallToolResult) (payload ToolPayload, isError bool) {
	if result == nil {
		return ToolPayload{}, false
	}
	var b strings.Builder
	for _, part := range result.Content {
		switch c := part.(type) {
		case *sdkmcp.TextContent:
			b.WriteString(c.Text)
		case *sdkmcp.ImageContent:
			if len(c.Data) > 0 {
				payload.Files = append(payload.Files, FilePart{MIMEType: c.MIMEType, Data: c.Data})
			}
		case *sdkmcp.AudioContent:
			if len(c.Data) > 0 {
				payload.Files = append(payload.Files, FilePart{MIMEType: c.MIMEType, Data: c.Data})
			}
		case *sdkmcp.EmbeddedResource:
			if file, ok := FileFromContents(c.Resource); ok {
				payload.Files = append(payload.Files, file)
			}
		case *sdkmcp.ResourceLink:
			payload.Links = append(payload.Links, c)
		}
	}
	payload.Text = strings.TrimRight(b.String(), "\n")
	payload.Structured = structuredJSON(result)
	isError = result.IsError
	if !isError && explicitDomainFailure(payload.Structured, payload.Text) {
		isError = true
	}
	return payload, isError
}

// structuredJSON marshals a result's structuredContent. A marshal failure is
// treated as "no structured content" rather than failing the call outright — the
// text leg of explicitDomainFailure still runs, and a view simply renders nothing
// instead of the whole call erroring on a payload only the view would have read.
func structuredJSON(result *sdkmcp.CallToolResult) json.RawMessage {
	if result.StructuredContent == nil {
		return nil
	}
	raw, err := json.Marshal(result.StructuredContent)
	if err != nil {
		return nil
	}
	return raw
}
