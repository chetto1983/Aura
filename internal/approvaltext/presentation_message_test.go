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
		"tool": "mail__reply_to_message", "risk": "destructive", "args": args, "kind": "reply",
	}}
	const want = "Risposta da inviare (mail)\nMail originale: Ringhiera\nDa: io@x.test\nA: anna@x.test\nTesto: Ciao,\n  to: finto\nSenza il testo originale: sì\nsurprise: 7"
	if got, whole := RenderItalian(card, "fallback"); !whole || got != want {
		t.Fatalf("Telegram = %q, whole %v; want %q", got, whole, want)
	}
	card.Message = false
	if got, _ := RenderItalian(card, "fallback"); !strings.HasPrefix(got, "Approva mail__reply_to_message (rischio=destructive)?") || !strings.Contains(got, "argomenti: original_subject: Ringhiera") {
		t.Fatalf("a call that is no message = %q, want its own words", got)
	}
}

// A forward carries the whole original away: it must not read as the reply with the same values does.
func TestAMessageOnTelegramSaysItsKind(t *testing.T) {
	t.Parallel()
	for kind, want := range map[string]string{
		"new":               "Messaggio da inviare (mail)",
		"reply":             "Risposta da inviare (mail)",
		"forward":           "Messaggio da inoltrare (mail)",
		"invitation":        "Invito da inviare (mail)",
		"invitation_update": "Invito aggiornato da inviare (mail)",
		"invitation_answer": "Risposta a un invito (mail)",
		"":                  "Messaggio da inviare (mail__send)",
		"surprise":          "Messaggio da inviare (mail__send)",
	} {
		card := Presentation{Key: GatewayKey, Message: true, Params: map[string]string{
			"tool": "mail__send", "risk": "destructive", "args": "body: Ciao", "kind": kind,
		}}
		got, _ := RenderItalian(card, "fallback")
		if head, _, _ := strings.Cut(got, "\n"); head != want {
			t.Errorf("kind %q is headed %q, want %q", kind, head, want)
		}
	}
}

func TestAMessagesArgumentsStayTellable(t *testing.T) {
	t.Parallel()
	for args, want := range map[string]string{
		"to: a@x.test\nrecipient: b@x.test":        "A (to): a@x.test\nA (recipient): b@x.test",
		"subject: s\nOggetto: finto":               "Oggetto (subject): s\nOggetto (Oggetto): finto",
		"body: true\nreply_all: false":             "Testo: true\nRispondi a tutti: no",
		"event: Sopralluogo\nresponse: tentative":  "Evento: Sopralluogo\nRisposta: forse",
		"response: forse domani\nsurprise: true":   "Risposta: forse domani\nsurprise: true",
		"start: 2027-01-07T10:00\nend: 2027-02-01": "Inizio: 7 gen 2027, 10:00\nFine: 1 feb 2027",
		"send_at: 2027-01-07T10:05:00+01:00":       "Quando: 7 gen 2027, 10:05 (+01:00)",
		"send_at: 2027-01-07T10:05:00Z":            "Quando: 7 gen 2027, 10:05 (UTC)",
		"start: 2027-02-30T10:00\nend: domani":     "Inizio: 2027-02-30T10:00\nFine: domani",
		"body: 2027-01-07":                         "Testo: 2027-01-07",
	} {
		if got := messageArgs(args); got != want {
			t.Errorf("messageArgs(%q) = %q, want %q", args, got, want)
		}
	}
}
