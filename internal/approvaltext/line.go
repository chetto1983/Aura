package approvaltext

import (
	"strings"

	"golang.org/x/text/unicode/norm"

	"github.com/chetto1983/aura/internal/utf8cut"
)

// LineStripped are the characters that frame markup and quoted text, which no line of a card keeps.
const LineStripped = "<>&\"`"

// LineText is s as one line of a card shows it, "" when it shows nothing. It folds with NFKC first,
// as the untrusted envelope does, so a fullwidth ＜ goes the way of <. The gateway passes every line
// through it (approvalLine); a tool that has to know whether a stored name shows anything, or how
// long it is there, asks here first.
func LineText(s string) string {
	return utf8cut.OneLine(strings.Map(func(r rune) rune {
		if strings.ContainsRune(LineStripped, r) {
			return -1
		}
		return r
	}, norm.NFKC.String(s)))
}
