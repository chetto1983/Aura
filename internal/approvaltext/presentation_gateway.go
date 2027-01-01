package approvaltext

import (
	"fmt"
	"sort"
	"strconv"
	"strings"
	"unicode/utf16"
	"unicode/utf8"
)

// MaxGatewayArgsBytes bounds the gateway card's argument values: room for a real mail body of
// several pages. FitGatewayArgs cuts a longer call to fit and the card's omitted params count
// what it left out.
const MaxGatewayArgsBytes = 16 << 10

// telegramMessageCap is the Bot API's limit on one message. It is counted here in UTF-16 code
// units, never fewer than the runes, so the card fits whichever of the two Telegram counts.
const telegramMessageCap = 4096

// continuationIndent starts every line of a value after its first, so only an argument's own
// line starts at the margin: a value cannot write a line that reads as another argument or as
// the card's oggetto.
const continuationIndent = "  "

// noArgs is the gateway card's args for a call with no arguments.
const noArgs = "(none)"

// GatewayArg is one argument as the gateway card shows it: its name, one line, and its value,
// writeOnly values already masked. A value with no name is a call whose arguments are not an
// object.
type GatewayArg struct{ Name, Value string }

// FittedArgs is the card's args text within a budget, with the characters cut from its values
// and the arguments left out because their names alone did not fit.
type FittedArgs struct {
	Text                      string
	OmittedChars, OmittedArgs int
}

// FitGatewayArgs prints one argument per line, the value's other lines indented, within budget
// units, unit giving each rune's cost. When the arguments do not fit, the longest values are cut
// to one common length and end in "…", so a long body gives way and every name and every short
// value still shows. Only when the names alone do not fit are the last arguments left out.
func FitGatewayArgs(args []GatewayArg, budget int, unit func(rune) int) FittedArgs {
	full := joinArgs(args, -1, unit)
	if textUnits(full, unit) <= budget {
		return FittedArgs{Text: full}
	}
	// The text grows with the arguments shown and with the limit on their values, so each search
	// finds the largest that fits: first the arguments whose names fit, then their values' limit.
	kept := max(0, sort.Search(len(args)+1, func(n int) bool { return textUnits(joinArgs(args[:n], 0, unit), unit) > budget })-1)
	shown := args[:kept]
	longest := 0
	for _, a := range shown {
		longest = max(longest, textUnits(a.Value, unit))
	}
	limit := sort.Search(longest+1, func(limit int) bool { return textUnits(joinArgs(shown, limit, unit), unit) > budget }) - 1
	fitted := FittedArgs{Text: joinArgs(shown, limit, unit), OmittedArgs: len(args) - kept}
	for _, a := range shown {
		if shown := capValue(a.Value, limit, unit); shown != a.Value {
			fitted.OmittedChars += utf8.RuneCountInString(a.Value) - utf8.RuneCountInString(strings.TrimSuffix(shown, "…"))
		}
	}
	return fitted
}

// joinArgs prints the arguments, each value cut to limit units when limit is not negative.
func joinArgs(args []GatewayArg, limit int, unit func(rune) int) string {
	var b strings.Builder
	for i, a := range args {
		if i > 0 {
			b.WriteByte('\n')
		}
		value := a.Value
		if limit >= 0 {
			value = capValue(value, limit, unit)
		}
		if a.Name != "" {
			b.WriteString(a.Name + ": ")
		}
		b.WriteString(strings.ReplaceAll(value, "\n", "\n"+continuationIndent))
	}
	return b.String()
}

// parseGatewayArgs reads the arguments back from a card's args text: a line at the margin opens
// an argument, an indented one continues its value.
func parseGatewayArgs(text string) []GatewayArg {
	var args []GatewayArg
	for line := range strings.SplitSeq(text, "\n") {
		if rest, ok := strings.CutPrefix(line, continuationIndent); ok && len(args) > 0 {
			args[len(args)-1].Value += "\n" + rest
			continue
		}
		name, value, named := strings.Cut(line, ": ")
		if !named {
			name, value = "", line
		}
		args = append(args, GatewayArg{Name: name, Value: value})
	}
	return args
}

// capValue cuts a value longer than limit units to fit them with its "…".
func capValue(value string, limit int, unit func(rune) int) string {
	if textUnits(value, unit) <= limit {
		return value
	}
	room, end := limit-unit('…'), 0
	for i, r := range value {
		if room -= unit(r); room < 0 {
			break
		}
		end = i + utf8.RuneLen(r)
	}
	return value[:end] + "…"
}

func textUnits(s string, unit func(rune) int) int {
	n := 0
	for _, r := range s {
		n += unit(r)
	}
	return n
}

// renderGatewayItalian is the gateway card in Italian, within one Telegram message, and whether
// it shows every value the card holds. When it does not fit, its longest values are cut as the
// card's own are (FitGatewayArgs), every name still shows, and a closing line says how much is
// missing and that the card is approved in the cockpit. A card whose target stands for its only
// argument has empty args, and no arguments line. The files follow the arguments. A message that leaves is headed and named in words
// (messageArgs).
func renderGatewayItalian(p Presentation) (string, bool) {
	params := p.Params
	head := fmt.Sprintf("Approva %s (rischio=%s)?\nQuesta azione mutante resta BLOCCATA finché non accetti.", params["tool"], params["risk"])
	var b strings.Builder
	b.WriteString(omittedLines(params))
	if target := params["target"]; target != "" {
		b.WriteString("\noggetto: " + target)
	}
	tail := b.String()
	args, files := params["args"], joinArgs(italianFiles(p), -1, utf8.RuneLen)
	switch {
	case p.Message:
		head, args = messageHead(params["kind"], params["tool"]), messageArgs(args)
	case args != "":
		head += "\nargomenti: "
	case files != "":
		head += "\n"
	}
	if args == noArgs {
		args = "(nessuno)"
	}
	if args != "" && files != "" {
		args += "\n"
	}
	args += files
	room := telegramMessageCap - utf16Len(head) - utf16Len(tail)
	if utf16Len(args) <= room {
		return head + args + tail, true
	}
	parsed := parseGatewayArgs(args)
	worst := cockpitNote(utf8.RuneCountInString(args), len(parsed))
	fitted := FitGatewayArgs(parsed, room-utf16Len(worst), utf16.RuneLen)
	return head + fitted.Text + tail + cockpitNote(fitted.OmittedChars, fitted.OmittedArgs), false
}

// cockpitNote closes a card Telegram had to cut: what it does not show, and where the card is
// seen whole and approved.
func cockpitNote(chars, args int) string {
	missing := italianCount(strconv.Itoa(chars), "carattere", "caratteri")
	if more := italianCount(strconv.Itoa(args), "argomento", "argomenti"); more != "" {
		missing = strings.TrimPrefix(missing+" e "+more, " e ")
	}
	return "\n\nTelegram non mostra " + missing + ": per vederli e approvare, apri questa conversazione nel cockpit."
}

// omittedLines says what the card's fitting cut (FitGatewayArgs), each on a line of its own led by
// a newline, or "" when it cut nothing: without it a cut argument list reads as complete.
func omittedLines(params map[string]string) string {
	var b strings.Builder
	for _, missing := range []string{italianCount(params["omitted"], "carattere", "caratteri"), italianCount(params["omitted_args"], "argomento", "argomenti")} {
		if missing != "" {
			b.WriteString("\n… " + missing + " oltre il limite della scheda.")
		}
	}
	return b.String()
}

// italianCount is "1 carattere" or "120 caratteri", "" for no count or zero.
func italianCount(n, one, other string) string {
	switch n {
	case "", "0":
		return ""
	case "1":
		return "1 " + one
	}
	return n + " " + other
}

func utf16Len(s string) int { return textUnits(s, utf16.RuneLen) }
