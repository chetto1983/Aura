package approvaltext

import (
	"strings"
	"testing"
)

// A message on Telegram reads as one: its parts under a person's words, as in the cockpit, and none of
// the call's own names. Any other call keeps them.
func TestAMessageOnTelegramHasAPersonsWords(t *testing.T) {
	t.Parallel()
	const args = "original_subject: Ringhiera\nfrom: io@x.test\nrecipients: anna@x.test\nbody: Ciao,\n  to: finto\nno_quote: true\nsurprise: 7"
	card := Presentation{Key: GatewayKey, Message: true, Params: map[string]string{
		"tool": "mail__reply_to_message", "risk": "destructive", "args": args,
	}}
	const want = "Messaggio da inviare (mail)\nMail originale: Ringhiera\nDa: io@x.test\nA: anna@x.test\nTesto: Ciao,\n  to: finto\nSenza il testo originale: sì\nsurprise: 7"
	if got, whole := RenderItalian(card, "fallback"); !whole || got != want {
		t.Fatalf("Telegram = %q, whole %v; want %q", got, whole, want)
	}
	card.Message = false
	if got, _ := RenderItalian(card, "fallback"); !strings.HasPrefix(got, "Approva mail__reply_to_message (rischio=destructive)?") || !strings.Contains(got, "argomenti: original_subject: Ringhiera") {
		t.Fatalf("a call that is no message = %q, want its own words", got)
	}
}
