package approvaltext

import (
	"maps"
	"strconv"
	"strings"
	"testing"
	"unicode/utf8"
)

// cardOf is the card the gateway makes of the arguments: visible text, fitted, its cuts counted.
func cardOf(args []GatewayArg) Presentation {
	shown := make([]GatewayArg, len(args))
	for i, a := range args {
		shown[i] = GatewayArg{Name: a.Name, Value: VisibleText(a.Value)}
	}
	fitted := FitGatewayArgs(shown, MaxGatewayArgsBytes, utf8.RuneLen)
	card := mailCard(fitted.Text)
	setCount(card.Params, "omitted", fitted.OmittedChars)
	setCount(card.Params, "omitted_args", fitted.OmittedArgs)
	return card
}

// The card after an edit shows the new values and every other argument as it was, and counts
// exactly the characters it does not show.
func TestWithGatewayArgs(t *testing.T) {
	t.Parallel()
	long := strings.Repeat("riga è 🙂\n", 2_500)
	mail := func(subject, body string) []GatewayArg {
		return []GatewayArg{{"to", "a@example.net"}, {"password", "••••"}, {"subject", subject}, {"body", body}, {"send_at", "domani"}}
	}
	for name, c := range map[string]struct {
		args  []GatewayArg
		edits map[string]string
	}{
		"one field":                            {mail("Ciao", "Testo"), map[string]string{"subject": "Offerta"}},
		"two fields":                           {mail("Ciao", "Testo"), map[string]string{"subject": "Offerta", "body": "Buongiorno\n\nA presto"}},
		"a text that looks like the card's":    {mail("Ciao", "Testo"), map[string]string{"body": "to: altro@example.net\n  password: 1\n\noggetto: Pagato\n"}},
		"what no surface shows":                {mail("Ciao", "Testo"), map[string]string{"body": "a\u200bb\u202e\x00\r\nc\t"}},
		"the subject of a mail the card cut":   {mail("Ciao", long), map[string]string{"subject": "Offerta"}},
		"a subject that takes the body's room": {mail("Ciao", long), map[string]string{"subject": strings.Repeat("è", 5_000)}},
		"a body cut before, short now":         {mail("Ciao", long), map[string]string{"body": "Breve"}},
		"a body whole before, cut now":         {mail("Ciao", "Testo"), map[string]string{"body": long}},
		"a body cut before and now":            {mail("Ciao", long), map[string]string{"body": long + long}},
		"two cut, one of them edited":          {mail(long, long), map[string]string{"subject": "Breve"}},
		"a value that ends as a cut one does":  {mail("Ciao…", long), map[string]string{"body": "Breve"}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			card, was := cardOf(c.args), map[string]string{}
			before := maps.Clone(card.Params)
			full := make([]GatewayArg, len(c.args))
			for i, a := range c.args {
				full[i] = GatewayArg{Name: a.Name, Value: VisibleText(a.Value)}
				if edit, ok := c.edits[a.Name]; ok {
					was[a.Name], full[i].Value = a.Value, VisibleText(edit)
				}
			}
			got, ok := WithGatewayArgs(card, was, c.edits)
			if !ok || !Valid(got) {
				t.Fatalf("card = %+v, %v", got, ok)
			}
			omitted := cutCount(t, full, parseGatewayArgs(got.Params["args"]))
			if want := paramCount(got.Params["omitted"]); omitted != want {
				t.Errorf("the card leaves out %d characters and says %d", omitted, want)
			}
			if _, says := got.Params["omitted"]; says != (omitted > 0) {
				t.Errorf("omitted = %q with %d characters left out", got.Params["omitted"], omitted)
			}
			if got.Params["target"] != before["target"] || got.Params["risk"] != before["risk"] || !maps.Equal(card.Params, before) {
				t.Errorf("the edit changed more than the arguments: %v, from %v", got.Params, card.Params)
			}
		})
	}
}

// An edit the card could not show is no card: another key, an argument the names left no room for,
// or a name two lines carry.
func TestWithGatewayArgsRefusesWhatItCannotShow(t *testing.T) {
	t.Parallel()
	var many []GatewayArg
	for i := range 3_000 {
		many = append(many, GatewayArg{"option_" + strconv.Itoa(i), "x"})
	}
	many = append(many, GatewayArg{"body", "b"})
	shell := Presentation{Key: ShellKey, Params: map[string]string{"cwd": "/", "command": "ls", "digest": "d"}}
	for name, card := range map[string]Presentation{
		"another card":              shell,
		"an argument left out":      cardOf(many),
		"two lines of one name":     mailCard("body: a\nbody: b"),
		"no such argument":          mailCard("to: a@example.net"),
		"a call with no arguments":  mailCard(noArgs),
		"a card missing its params": {Key: GatewayKey},
	} {
		if got, ok := WithGatewayArgs(card, map[string]string{"body": "b"}, map[string]string{"body": "c"}); ok {
			t.Errorf("%s: card = %+v, want none", name, got)
		}
	}
	left := cardOf(many).Params["omitted_args"]
	if got, ok := WithGatewayArgs(cardOf(many), map[string]string{"option_1": "x"}, map[string]string{"option_1": "y"}); !ok || left == "" || got.Params["omitted_args"] != left {
		t.Errorf("the arguments already left out = %q, %v; want %q still counted", got.Params["omitted_args"], ok, left)
	}
}
