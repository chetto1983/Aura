package gateway

import (
	"strings"

	"github.com/chetto1983/aura/internal/approvaltext"
	"github.com/chetto1983/aura/internal/utf8cut"
)

// maxApprovalLineRunes bounds one line of operator-visible approval text (spec 2026-10-12).
const maxApprovalLineRunes = 120

// approvalLine is the one sanitizer for operator-visible approval text that comes from the
// model or from stored data: argument keys and the scope labels on the parked call's card,
// and a tool's description of its target, which only the operator sees. Line breaks
// and other whitespace become single spaces, control and invisible format characters (bidi
// overrides, zero-width and tag characters, variation selectors) and the markup ones are removed
// (approvaltext.LineText), and the result is cut to 120 runes.
//
// It is structural: it stops markup and line forgery. It is not an injection defence, and the
// words it keeps can still say anything.
func approvalLine(s string) string {
	return strings.TrimRight(utf8cut.RunePrefix(approvaltext.LineText(s), maxApprovalLineRunes), " ")
}
