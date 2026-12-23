package agent

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/chetto1983/aura/internal/approvaltext"
	"github.com/chetto1983/aura/internal/utf8cut"
)

// operatorEdited is the note's first line.
const operatorEdited = "The operator edited your message before approving it. These fields differ from your call:\n"

// maxNotedEditBytes bounds each value in the note.
const maxNotedEditBytes = 16 << 10

// withOperatorNote puts what the operator changed in an approved message ahead of its result, so
// the model does not go on believing its own text went out. The note stands outside the result's
// untrusted frame: it is Aura speaking, as its tag says. A call that did not run changed nothing,
// and has none.
func (a *LlmAgent) withOperatorNote(run toolRunResult) string {
	if !run.Executed || run.Refused || run.Result.NotRun {
		return run.Preview
	}
	return OperatorNote(a.approvedRun[run.ToolCallID].OperatorEdits) + run.Preview
}

// OperatorNote names each edited field with its new text as a JSON string, "" when nothing was
// edited. The text can quote somebody else's words: escaped, it neither ends the note nor opens a tag.
func OperatorNote(edits []approvaltext.FieldValue) string {
	if len(edits) == 0 {
		return ""
	}
	lines := make([]string, len(edits))
	for i, edit := range edits {
		shown := utf8cut.Prefix(edit.Value, maxNotedEditBytes)
		lines[i] = edit.Name + " = " + jsonText(shown)
		if left := utf8.RuneCountInString(edit.Value[len(shown):]); left > 0 {
			lines[i] += fmt.Sprintf(" … and %d more characters", left)
		}
	}
	return auraNote(operatorEdited+promptTextEscaper.Replace(strings.Join(lines, "\n"))) + "\n"
}

// jsonText is s as a JSON string that keeps <, > and & as they are: the note escapes them as the
// untrusted frame does.
func jsonText(s string) string {
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	_ = enc.Encode(s) // a string always encodes
	return strings.TrimSuffix(b.String(), "\n")
}
