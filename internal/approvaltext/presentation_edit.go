package approvaltext

import (
	"maps"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

// FieldValue is one field of a message and its text.
type FieldValue struct {
	Name  string `json:"name"`
	Value string `json:"value"`
}

// VisibleText drops what no surface can show and a card may not carry: control characters, NUL
// included, other than line breaks and tabs, and the invisible format characters (bidi controls,
// zero-width and tag characters).
func VisibleText(s string) string {
	return strings.Map(func(r rune) rune {
		if r == '\n' || r == '\t' {
			return r
		}
		if unicode.IsControl(r) || unicode.Is(unicode.Cf, r) {
			return -1
		}
		return r
	}, strings.ToValidUTF8(s, "�"))
}

// WithGatewayArgs is the gateway's card once the operator changed some of its arguments: was and
// edits hold those arguments by name, as the call had them and as they are now. The card is
// rewritten from its own text, so a masked value stays masked and no tool schema is needed. The
// values are fitted again (FitGatewayArgs), and what the card had already cut from a value nobody
// edited stays counted. ok is false when the card is not the gateway's or does not show each
// edited argument on one line of its own: such an edit could not be shown.
func WithGatewayArgs(p Presentation, was, edits map[string]string) (_ Presentation, ok bool) {
	if p.Key != GatewayKey {
		return Presentation{}, false
	}
	args := parseGatewayArgs(p.Params["args"])
	carried, shown := paramCount(p.Params["omitted"]), map[string]int{}
	for i, a := range args {
		edit, edited := edits[a.Name]
		if !edited {
			continue
		}
		shown[a.Name]++
		carried -= omittedRunes(VisibleText(was[a.Name]), a.Value)
		args[i].Value = VisibleText(edit)
	}
	for name := range edits {
		if shown[name] != 1 {
			return Presentation{}, false
		}
	}
	fitted := FitGatewayArgs(args, MaxGatewayArgsBytes, utf8.RuneLen)
	omitted := fitted.OmittedChars + carried
	for i, a := range parseGatewayArgs(fitted.Text) {
		if _, edited := edits[a.Name]; !edited && carried > 0 && a.Value != args[i].Value && strings.HasSuffix(args[i].Value, "…") {
			omitted-- // cut a second time: the first cut's "…" is no character of the value
		}
	}
	p.Params = maps.Clone(p.Params)
	p.Params["args"] = fitted.Text
	setCount(p.Params, "omitted", omitted)
	setCount(p.Params, "omitted_args", fitted.OmittedArgs+paramCount(p.Params["omitted_args"]))
	return p, Valid(p)
}

// omittedRunes is how many characters of full a card left out when it shows shown.
func omittedRunes(full, shown string) int {
	if shown == full {
		return 0
	}
	return utf8.RuneCountInString(full) - utf8.RuneCountInString(strings.TrimSuffix(shown, "…"))
}

func setCount(params map[string]string, name string, n int) {
	if n <= 0 {
		delete(params, name)
		return
	}
	params[name] = strconv.Itoa(n)
}
