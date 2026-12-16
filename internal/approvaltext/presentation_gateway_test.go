package approvaltext

import (
	"encoding/json"
	"fmt"
	"maps"
	"strings"
	"testing"
	"unicode/utf16"
	"unicode/utf8"
)

const telegramCut = "\n[… altri %d caratteri non mostrati qui: li vedi nel cockpit]\n"

func mailCard(args string) Presentation {
	return Presentation{Key: GatewayKey, Params: map[string]string{
		"tool": "mail__send_message", "risk": "destructive", "args": args, "target": "Posta di Davide",
	}}
}

// assertTelegramCut checks that the Italian card fits one Telegram message and that the values it
// shows are the head and tail of args, with the count of characters between them.
func assertTelegramCut(t *testing.T, card Presentation) string {
	t.Helper()
	if !Valid(card) {
		t.Fatalf("card with %d bytes of args is not valid", len(card.Params["args"]))
	}
	got := RenderItalian(card, "fallback")
	if n := len(utf16.Encode([]rune(got))); n > 4096 || !utf8.ValidString(got) {
		t.Fatalf("Telegram card is %d UTF-16 units (valid UTF-8 %v), over one message", n, utf8.ValidString(got))
	}
	const header = "Approva mail__send_message (rischio=destructive)?\nQuesta azione mutante resta BLOCCATA finché non accetti.\nargomenti: "
	args := card.Params["args"]
	shown, ok := strings.CutPrefix(got, header)
	if !ok || !strings.HasSuffix(shown, "\noggetto: Posta di Davide") {
		t.Fatalf("Telegram card = %q, want the header and the target", got)
	}
	shown = strings.TrimSuffix(shown, "\noggetto: Posta di Davide")
	start := strings.Index(shown, "\n[… altri ")
	end := strings.Index(shown, "]\n")
	if start < 0 || end < start {
		t.Fatalf("Telegram card = %q, want the line that says what it left out", got)
	}
	head, tail := shown[:start], shown[end+len("]\n"):]
	var omitted int
	if _, err := fmt.Sscanf(shown[start:], telegramCut, &omitted); err != nil {
		t.Fatalf("cut line %q: %v", shown[start:end+2], err)
	}
	if !strings.HasPrefix(args, head) || !strings.HasSuffix(args, tail) ||
		omitted != utf8.RuneCountInString(args)-utf8.RuneCountInString(head)-utf8.RuneCountInString(tail) {
		t.Fatalf("Telegram shows %q … %q and says %d left out, want the head and tail of the args and the count between", head, tail, omitted)
	}
	return tail
}

// A mail body of 10 000 characters fits the card, and Telegram, whose message holds 4096, shows
// its start and the arguments after it, with the count of characters the cockpit shows instead.
func TestRenderItalianFitsALongBodyInOneTelegramMessage(t *testing.T) {
	t.Parallel()
	var body strings.Builder
	for i := 0; body.Len() < 10_000; i++ {
		fmt.Fprintf(&body, "riga %d del messaggio <b>importante</b>\n", i)
	}
	text := body.String()[:10_000]
	card := mailCard("to: a@example.net\nsubject: Ciao\nbody: " + text + "\nsend_at: 2026-12-17T09:00:00+01:00\npassword: ••••")
	tail := assertTelegramCut(t, card)
	if !strings.HasSuffix(tail, "\nsend_at: 2026-12-17T09:00:00+01:00\npassword: ••••") || !strings.HasPrefix(RenderItalian(card, ""), "Approva mail__send_message") {
		t.Fatalf("Telegram tail = %q, want the arguments after the body", tail)
	}

	emoji := mailCard("to: a@example.net\nbody: " + strings.Repeat("🙂è", 2_500))
	assertTelegramCut(t, emoji)
}

func TestRenderItalianShowsAShortCardWhole(t *testing.T) {
	t.Parallel()
	card := mailCard("to: a@example.net\nbody: riga 1\nriga 2")
	want := "Approva mail__send_message (rischio=destructive)?\nQuesta azione mutante resta BLOCCATA finché non accetti.\nargomenti: to: a@example.net\nbody: riga 1\nriga 2\noggetto: Posta di Davide"
	if got := RenderItalian(card, "fallback"); got != want {
		t.Fatalf("RenderItalian = %q, want %q", got, want)
	}
	card.Params["omitted"] = "120"
	want = strings.Replace(want, "\noggetto:", "\n… altri 120 caratteri non mostrati: la scheda ha un limite di lunghezza.\noggetto:", 1)
	if got := RenderItalian(card, "fallback"); got != want {
		t.Fatalf("RenderItalian = %q, want %q", got, want)
	}
}

// The card travels inside the pause's resume context: line breaks, masks, emoji, quotes and
// markup come back as the gateway wrote them.
func TestGatewayCardWithValuesRoundTrips(t *testing.T) {
	t.Parallel()
	card := mailCard("to: a@example.net\nbody: \"<b>Ciao</b>\" 🙂 è\n\triga 2\npassword: ••••\namount: 1e21")
	card.Params["omitted"] = "42"
	raw, err := ToolApprovalContext("mail__send_message", card)
	if err != nil {
		t.Fatalf("ToolApprovalContext: %v", err)
	}
	var stored map[string]any
	if err := json.Unmarshal(raw, &stored); err != nil {
		t.Fatal(err)
	}
	again, err := json.Marshal(stored)
	if err != nil {
		t.Fatal(err)
	}
	got, ok := FromContext(again)
	if !ok || !maps.Equal(got.Params, card.Params) {
		t.Fatalf("round trip = %+v, %v; want %+v", got, ok, card)
	}
}
