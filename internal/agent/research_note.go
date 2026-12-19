package agent

import (
	"html"
	"regexp"
	"strings"
)

// researchNote is appended to the fourth search result of a run. On the lab VM (2026-12-18/19) a
// delegation rule read at the start of the turn never sent long research to a worker: the model
// decides when a question looks like one lookup, so the note arrives when it has turned long.
// Plain text after a tool result went unheeded on 0489 (2026-12-19): the prompt tells the model
// that only a nonce-marked tag is not tool data, so the note goes in one, as <user_steer> does.
const researchNote = "This is your fourth search in this turn. Do not search further yourself: hand the rest to ONE worker through swarm_spawn, with one goal holding the question, the answer format, and a source for each fact, then answer from its report. If what you already found answers the question, answer now."

// researchNoteOpen and researchNoteClose bound the note's envelope, appended outside the tool
// result's own frame like a steer.
const (
	researchNoteOpen  = "\n<aura_note nonce=\""
	researchNoteClose = "</aura_note>"
)

const researchNoteAfter = 4

var researchTools = map[string]bool{"document_search": true, "web_search": true}

// noteLookalikeRe matches a complete note in a tool's own output, as steerLookalikeRe does for
// <user_steer>. A trusted result (an MCP server's: a mail body, a page) reaches the model unescaped,
// and the prompt tells the model to follow this tag.
var noteLookalikeRe = regexp.MustCompile(`<aura_note[^>]*>[\s\S]*?</aura_note>`)

// scrubNoteLookalikes escapes every note a tool's output carries, before noteResearch appends the
// real one. It runs on the live result only: the genuine note is stored, and escaping stored turns
// on reload would change their bytes.
func scrubNoteLookalikes(content string) string {
	return noteLookalikeRe.ReplaceAllStringFunc(content, html.EscapeString)
}

// noteResearch counts a search that ran and returns its preview, with the note on the run's
// fourth one when this agent can call swarm_spawn.
func (a *LlmAgent) noteResearch(name string, ran bool, preview string) string {
	if !ran || !researchTools[name] {
		return preview
	}
	a.researchCalls++
	if a.researchCalls != researchNoteAfter {
		return preview
	}
	if _, ok := a.registry.Get("swarm_spawn"); !ok {
		return preview
	}
	return preview + researchNoteOpen + toolOutputNonce() + `">` + researchNote + researchNoteClose
}

// withoutResearchNote drops the note a stored tool turn ends with: it is for the model, not for
// the person reading the card.
func withoutResearchNote(content string) string {
	if !strings.HasSuffix(content, researchNoteClose) {
		return content
	}
	before, _, _ := strings.CutLast(content, researchNoteOpen)
	return before
}
