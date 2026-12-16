package approvaltext

import (
	"fmt"
	"strings"
	"unicode/utf16"
	"unicode/utf8"
)

// MaxGatewayArgsBytes bounds the gateway card's argument values: room for a real mail body of
// several pages. The gateway cuts a longer value to fit and names the characters it left out in
// the card's omitted param.
const MaxGatewayArgsBytes = 16 << 10

// telegramMessageCap is the Bot API's limit on one message. It is counted here in UTF-16 code
// units, never fewer than the runes, so the card fits whichever of the two Telegram counts.
const telegramMessageCap = 4096

// renderGatewayItalian is the gateway card in Italian, within one Telegram message. When the
// values do not fit, their middle gives way: the first arguments (the recipient, the subject) and
// the last ones stay, and a line in their place says how many characters Telegram does not show
// and that the cockpit does.
func renderGatewayItalian(params map[string]string) string {
	args := params["args"]
	if args == "(none)" {
		args = "(nessuno)"
	}
	head := fmt.Sprintf("Approva %s (rischio=%s)?\nQuesta azione mutante resta BLOCCATA finché non accetti.\nargomenti: ", params["tool"], params["risk"])
	var tail string
	if omitted := params["omitted"]; omitted != "" {
		tail += "\n… altri " + omitted + " caratteri non mostrati: la scheda ha un limite di lunghezza."
	}
	if target := params["target"]; target != "" {
		tail += "\noggetto: " + target
	}
	return head + elideMiddle(args, telegramMessageCap-utf16Len(head)-utf16Len(tail)) + tail
}

// elideMiddle fits s in room UTF-16 units: two thirds of the room for its start, one third for its
// end, which begins on a line of its own when it can.
func elideMiddle(s string, room int) string {
	if utf16Len(s) <= room {
		return s
	}
	cut := func(n int) string {
		return fmt.Sprintf("\n[… altri %d caratteri non mostrati qui: li vedi nel cockpit]\n", n)
	}
	total := utf8.RuneCountInString(s)
	avail := max(room-utf16Len(cut(total)), 0)
	head := utf16Prefix(s, avail-avail/3)
	tail := utf16Suffix(s[len(head):], avail/3)
	if start := len(s) - len(tail); start > 0 && s[start-1] != '\n' {
		if i := strings.IndexByte(tail, '\n'); i >= 0 {
			tail = tail[i+1:]
		}
	}
	return head + cut(total-utf8.RuneCountInString(head)-utf8.RuneCountInString(tail)) + tail
}

func utf16Len(s string) int {
	n := 0
	for _, r := range s {
		n += utf16.RuneLen(r)
	}
	return n
}

// utf16Prefix is the longest prefix of s within n UTF-16 units.
func utf16Prefix(s string, n int) string {
	for i, r := range s {
		if n -= utf16.RuneLen(r); n < 0 {
			return s[:i]
		}
	}
	return s
}

// utf16Suffix is the longest suffix of s within n UTF-16 units.
func utf16Suffix(s string, n int) string {
	end := len(s)
	for end > 0 {
		r, size := utf8.DecodeLastRuneInString(s[:end])
		if n -= utf16.RuneLen(r); n < 0 {
			break
		}
		end -= size
	}
	return s[end:]
}
