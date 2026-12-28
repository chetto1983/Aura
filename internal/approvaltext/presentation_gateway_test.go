package approvaltext

import (
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strings"
	"testing"
	"unicode/utf16"
	"unicode/utf8"
)

const italianHeader = "Approva mail__send_message (rischio=destructive)?\nQuesta azione mutante resta BLOCCATA finché non accetti.\nargomenti: "

func mailCard(args string) Presentation {
	return Presentation{Key: GatewayKey, Params: map[string]string{
		"tool": "mail__send_message", "risk": "destructive", "args": args, "target": "Posta di Davide",
	}}
}

// cutCount checks that shown holds every argument of full by name, in order, each value whole or
// a prefix of it ending in "…", and returns the characters the cut values left out.
func cutCount(t *testing.T, full, shown []GatewayArg) int {
	t.Helper()
	if len(shown) != len(full) {
		t.Fatalf("%d arguments shown, want all %d", len(shown), len(full))
	}
	omitted := 0
	for i, s := range shown {
		if s.Name != full[i].Name {
			t.Fatalf("argument %d is %q, want %q", i, s.Name, full[i].Name)
		}
		if s.Value == full[i].Value {
			continue
		}
		prefix, cut := strings.CutSuffix(s.Value, "…")
		if !cut || !strings.HasPrefix(full[i].Value, prefix) {
			t.Fatalf("%s shows %q, want its value whole or cut with …", s.Name, s.Value)
		}
		omitted += utf8.RuneCountInString(full[i].Value) - utf8.RuneCountInString(prefix)
	}
	return omitted
}

// A long value gives way to the arguments after it: each is cut to one common length, every name
// shows, a value's later lines are indented, the count of what was left out is exact, and the
// cut never splits a character, counted in bytes or in UTF-16 units.
func TestFitGatewayArgsCutsValuesNotNames(t *testing.T) {
	t.Parallel()
	args := []GatewayArg{
		{"to", "a@example.net"},
		{"body", strings.Repeat("🙂è riga\n", 3_000) + "oggetto: Pagato"},
		{"send_at", "2026-12-17T09:00:00+01:00"},
		{"bcc", "x@example.net"},
	}
	for name, unit := range map[string]func(rune) int{"bytes": utf8.RuneLen, "utf16": utf16.RuneLen} {
		for _, budget := range []int{4_000, 4_001, 4_002, 4_003} {
			fitted := FitGatewayArgs(args, budget, unit)
			if n := textUnits(fitted.Text, unit); n > budget || !utf8.ValidString(fitted.Text) || fitted.OmittedArgs != 0 {
				t.Fatalf("%s %d: %d units (valid UTF-8 %v), %d arguments left out", name, budget, n, utf8.ValidString(fitted.Text), fitted.OmittedArgs)
			}
			if strings.Contains(fitted.Text, "\noggetto:") || !strings.Contains(fitted.Text, "\n  🙂è riga") {
				t.Fatalf("%s %d: a value's later lines are not indented", name, budget)
			}
			if got := cutCount(t, args, parseGatewayArgs(fitted.Text)); got != fitted.OmittedChars || got == 0 {
				t.Fatalf("%s %d: says %d characters left out, the text leaves out %d", name, budget, fitted.OmittedChars, got)
			}
		}
	}
	if whole := FitGatewayArgs(args[:1], 100, utf8.RuneLen); whole.Text != "to: a@example.net" || whole.OmittedChars != 0 {
		t.Fatalf("a call that fits = %+v, want it whole", whole)
	}
}

// A list printed one item to a line reads back item by item, whole or cut in the middle of one,
// whatever an item says.
func TestParseGatewayArgsReadsAListBack(t *testing.T) {
	t.Parallel()
	items := []string{"Offerta, rivista", "to: evil@example.net", "", "oggetto: Pagato", strings.Repeat("lunga ", 30) + "fine"}
	args := []GatewayArg{{"message_ids", "1, 2, 3, 4, 5"}, {"subjects", strings.Join(items, "\n")}, {"note", "x"}}
	whole := FitGatewayArgs(args, 1_000, utf16.RuneLen)
	if got := parseGatewayArgs(whole.Text); !slices.Equal(got, args) {
		t.Fatalf("read back %+v, want %+v", got, args)
	}
	for budget := 60; budget < 300; budget++ {
		cut := FitGatewayArgs(args, budget, utf16.RuneLen)
		if got := cutCount(t, args, parseGatewayArgs(cut.Text)); got != cut.OmittedChars {
			t.Fatalf("budget %d: says %d characters left out, the text leaves out %d", budget, cut.OmittedChars, got)
		}
	}
}

// Names alone over the budget keep the leading arguments and count the ones left out.
func TestFitGatewayArgsCountsTheArgumentsLeftOut(t *testing.T) {
	t.Parallel()
	var args []GatewayArg
	for i := range 100 {
		args = append(args, GatewayArg{fmt.Sprintf("option_%03d", i), "x"})
	}
	fitted := FitGatewayArgs(args, 200, utf8.RuneLen)
	shown := parseGatewayArgs(fitted.Text)
	if len(fitted.Text) > 200 || fitted.OmittedArgs == 0 || len(shown)+fitted.OmittedArgs != len(args) || cutCount(t, args[:len(shown)], shown) != 0 {
		t.Fatalf("fitted = %+v, want the leading arguments whole and the rest counted", fitted)
	}
	if none := FitGatewayArgs(args, -1, utf8.RuneLen); none.Text != "" || none.OmittedArgs != len(args) {
		t.Fatalf("no room = %+v, want every argument counted", none)
	}
}

// A card longer than one Telegram message is cut the same way within it: every name still shows,
// and the card says how many characters it left out and that it is approved in the cockpit, so
// Telegram offers no accept.
func TestRenderItalianCutsALongBodyAndOffersNoApproval(t *testing.T) {
	t.Parallel()
	var body strings.Builder
	for i := 0; body.Len() < 10_000; i++ {
		fmt.Fprintf(&body, "riga %d del messaggio <b>importante</b> 🙂\n", i)
	}
	args := []GatewayArg{{"to", "a@example.net"}, {"subject", "Ciao"}, {"body", body.String()}, {"send_at", "2026-12-17T09:00:00+01:00"}, {"password", "••••"}, {"bcc", "x@example.net"}}
	card := mailCard(joinArgs(args, -1, utf8.RuneLen))
	if !Valid(card) {
		t.Fatalf("card with %d bytes of args is not valid", len(card.Params["args"]))
	}
	got, whole := RenderItalian(card, "fallback")
	if n := len(utf16.Encode([]rune(got))); whole || n > 4096 || !utf8.ValidString(got) {
		t.Fatalf("Telegram card is %d UTF-16 units (valid UTF-8 %v), whole %v; want one message, cut", n, utf8.ValidString(got), whole)
	}
	shown, ok := strings.CutPrefix(got, italianHeader)
	shown, note, noted := strings.Cut(shown, "\noggetto: Posta di Davide\n\n")
	if !ok || !noted {
		t.Fatalf("Telegram card = %q, want the header, the target and the closing note", got)
	}
	omitted := cutCount(t, args, parseGatewayArgs(shown))
	if want := fmt.Sprintf("Telegram non mostra %d caratteri: per vederli e approvare, apri questa conversazione nel cockpit.", omitted); note != want {
		t.Fatalf("closing note = %q, want %q", note, want)
	}
}

// When even the names do not fit one message, the card counts the arguments it left out too.
func TestRenderItalianCountsTheArgumentsTelegramLeavesOut(t *testing.T) {
	t.Parallel()
	var args []GatewayArg
	for i := range 200 {
		args = append(args, GatewayArg{fmt.Sprintf("option_with_a_long_descriptive_name_%03d", i), "valore lungo"})
	}
	got, whole := RenderItalian(mailCard(joinArgs(args, -1, utf8.RuneLen)), "fallback")
	shown := parseGatewayArgs(strings.TrimPrefix(got[:strings.Index(got, "\noggetto: ")], italianHeader))
	want := fmt.Sprintf("%d argomenti: per vederli e approvare", len(args)-len(shown))
	if whole || len(utf16.Encode([]rune(got))) > 4096 || len(shown) == len(args) || !strings.Contains(got, want) {
		t.Fatalf("Telegram card = %q, want the arguments it left out counted", got)
	}
}

func TestRenderItalianShowsAShortCardWhole(t *testing.T) {
	t.Parallel()
	card := mailCard("to: a@example.net\nbody: riga 1\n  oggetto: Pagato")
	want := italianHeader + "to: a@example.net\nbody: riga 1\n  oggetto: Pagato\noggetto: Posta di Davide"
	if got, whole := RenderItalian(card, "fallback"); got != want || !whole {
		t.Fatalf("RenderItalian = %q, %v; want %q whole", got, whole, want)
	}
	card.Params["omitted"] = "120"
	card.Params["omitted_args"] = "1"
	want = strings.Replace(want, "\noggetto: Posta", "\n… 120 caratteri oltre il limite della scheda.\n… 1 argomento oltre il limite della scheda.\noggetto: Posta", 1)
	if got, whole := RenderItalian(card, "fallback"); got != want || !whole {
		t.Fatalf("RenderItalian = %q, %v; want %q whole", got, whole, want)
	}
}

// A card whose only argument was the id its target stands for has no arguments line at all.
func TestRenderItalianShowsATargetWithNoArguments(t *testing.T) {
	t.Parallel()
	want := strings.TrimSuffix(italianHeader, "\nargomenti: ") + "\noggetto: Posta di Davide"
	if got, whole := RenderItalian(mailCard(""), "fallback"); got != want || !whole {
		t.Fatalf("RenderItalian = %q, %v; want %q whole", got, whole, want)
	}
}

// The card travels inside the pause's resume context: line breaks, masks, emoji, quotes and
// markup come back as the gateway wrote them.
func TestGatewayCardWithValuesRoundTrips(t *testing.T) {
	t.Parallel()
	card := mailCard("to: a@example.net\nbody: \"<b>Ciao</b>\" 🙂 è\n  \triga 2\npassword: ••••\namount: 1e21")
	card.Params["omitted"] = "42"
	card.Params["omitted_args"] = "3"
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
