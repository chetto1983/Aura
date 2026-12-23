package agent

import (
	"regexp"

	"github.com/chetto1983/aura/internal/conversations"
)

// auraNoteOpen and auraNoteClose bound what the runtime tells the model beside a tool result,
// outside the result's own frame. The system prompt names the tag (SteerChannelNote).
const (
	auraNoteOpen  = `<aura_note nonce="`
	auraNoteClose = `</aura_note>`
)

// auraNote is text in Aura's own voice. text holds no "<": what a person or a tool wrote is escaped
// first, or it could end the note or open another.
func auraNote(text string) string {
	return auraNoteOpen + toolOutputNonce() + `">` + text + auraNoteClose
}

// A stored tool turn starts with the note on the operator's edits and ends with the research note,
// each with one line break between it and the result.
var (
	leadingNote  = regexp.MustCompile(`\A<aura_note nonce="[0-9a-f]+">([^<]*)</aura_note>\n`)
	trailingNote = regexp.MustCompile(`\n<aura_note nonce="[0-9a-f]+">[^<]*</aura_note>\z`)
)

// withoutAuraNotes drops both: they are for the model, not for the person reading the card.
func withoutAuraNotes(content string) string {
	return trailingNote.ReplaceAllString(leadingNote.ReplaceAllString(content, ""), "")
}

// ToolOutputWithEdits is PlainToolOutput for a file its owner keeps once the approval records are
// gone: what they edited in a message stays ahead of its result, as the model was told it.
func ToolOutputWithEdits(content string) string {
	plain := PlainToolOutput(content)
	if edits := leadingNote.FindStringSubmatch(content); edits != nil {
		return unescapePromptText(edits[1]) + "\n\n" + plain
	}
	return plain
}

// noteTag matches the start of each note tag in a tool's own output, one without its pair too: a
// genuine note later in the same turn would complete it.
var noteTag = regexp.MustCompile(`(?i)<(/?aura_note)`)

// scrubHostTags escapes every tag of the host's that a tool's output carries: a steer's and a
// note's. A trusted result (an MCP server's: a mail body, a page) reaches the model unescaped, and
// the prompt tells the model to follow both. It runs on the live result, before the genuine notes
// are added: they are stored, and escaping stored turns on reload would change their bytes.
func scrubHostTags(content string) string {
	return noteTag.ReplaceAllString(conversations.ScrubSteerLookalikes(content), "&lt;$1")
}
