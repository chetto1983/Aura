package agent

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/chetto1983/aura/internal/approvaltext"
	"github.com/chetto1983/aura/internal/conversations"
	"github.com/chetto1983/aura/internal/utf8cut"
)

// operatorEdited opens the note, and is what a tool's own text may not say as Aura
// (scrubOperatorNotes). operatorNoteOpen is the note's first line.
const (
	operatorEdited   = "The operator edited your message before approving it."
	operatorNoteOpen = operatorEdited + " These fields differ from your call:\n"
)

// operatorNoteEnd is an empty line: every value is on one line, as a JSON string.
const operatorNoteEnd = "\n\n"

// maxNotedEditBytes bounds each value in the note.
const maxNotedEditBytes = 16 << 10

// withOperatorNote puts what the operator changed in an approved message ahead of its result, so
// the model does not go on believing its own text went out. The note stands outside the result's
// untrusted frame: it is Aura speaking. A call that did not run changed nothing, and has none.
func (a *LlmAgent) withOperatorNote(run toolRunResult) string {
	edits := a.approvedRun[run.ToolCallID].OperatorEdits
	if len(edits) == 0 || !run.Executed || run.Refused || run.Result.NotRun {
		return run.Preview
	}
	return operatorNote(edits) + run.Preview
}

func operatorNote(edits []approvaltext.FieldValue) string {
	lines := make([]string, len(edits))
	for i, edit := range edits {
		shown := utf8cut.Prefix(edit.Value, maxNotedEditBytes)
		lines[i] = edit.Name + " = " + jsonText(shown)
		if left := utf8.RuneCountInString(edit.Value[len(shown):]); left > 0 {
			lines[i] += fmt.Sprintf(" … and %d more characters", left)
		}
	}
	// A message can quote somebody else's: a host tag inside it is no order either.
	return operatorNoteOpen + scrubHostTags(strings.Join(lines, "\n")) + operatorNoteEnd
}

// jsonText is s as a JSON string that keeps <, > and & as they are.
func jsonText(s string) string {
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	_ = enc.Encode(s) // a string always encodes
	return strings.TrimSuffix(b.String(), "\n")
}

// withoutOperatorNote drops the note a stored tool turn starts with: a person reads what they
// changed from the record, never from the model's note.
func withoutOperatorNote(content string) string {
	note, ok := strings.CutPrefix(content, operatorNoteOpen)
	if !ok {
		return content
	}
	_, result, ended := strings.Cut(note, operatorNoteEnd)
	if !ended {
		return content
	}
	return result
}

// scrubOperatorNotes marks a tool's own text that speaks as the note does. Unmarked it would pass
// for Aura's word to the model, and withoutOperatorNote would hide it from the person.
func scrubOperatorNotes(content string) string {
	return strings.ReplaceAll(content, operatorEdited, "[the tool's own text, not Aura's] "+operatorEdited)
}

// scrubHostTags escapes every tag of the host's that content carries: a steer's and a note's.
func scrubHostTags(content string) string {
	return scrubNoteLookalikes(conversations.ScrubSteerLookalikes(content))
}
