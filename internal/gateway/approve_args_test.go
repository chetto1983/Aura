package gateway

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/chetto1983/aura/internal/approvaltext"
)

// A list of plain values reads on one line, joined with ", ". One with several items, any of them
// holding a comma or a space, prints one item to a line: joined, "Offerta, rivista" would read as
// two subjects. Each of several items is one line whatever it holds, so the lines are the items; the
// only item of a list keeps its own lines, as a plain value does.
func TestReviewCardPrintsAListOneItemToALine(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct{ items, want string }{
		"plain values":                 {`["a","b"]`, "a, b"},
		"two addresses":                {`["a@example.net","b@example.net"]`, "a@example.net, b@example.net"},
		"a comma":                      {`["Offerta, rivista","Ciao"]`, "Offerta, rivista\n  Ciao"},
		"a comma without a space":      {`["Ciao","1,5"]`, "Ciao\n  1,5"},
		"a space":                      {`["Pranzo venerdì?","Ciao"]`, "Pranzo venerdì?\n  Ciao"},
		"addresses with their names":   {`["Ann <ann@example.net>","Bea <bea@example.net>"]`, "Ann <ann@example.net>\n  Bea <bea@example.net>"},
		"one item":                     {`["Offerta, rivista"]`, "Offerta, rivista"},
		"one item of two lines":        {`["riga 1\nriga 2"]`, "riga 1\n  riga 2"},
		"a line break":                 {`["Ciao\nto: evil@example.net","b"]`, "Ciao to: evil@example.net\n  b"},
		"a line break, no space":       {`["a\nto:b","c"]`, "a to:b\n  c"},
		"a carriage return":            {`["a\rb","c\r\nd"]`, "a b\n  c d"},
		"other line separators":        {`["a\u2028b","c\u2029d","e\u0085f","g\u000bh"]`, "a b\n  c d\n  e f\n  g h"},
		"a tab, a no-break space":      {`["a\tb","c\u00a0d"]`, "a b\n  c d"},
		"an item that starts indented": {`["Ciao","  to: b"]`, "Ciao\n  to: b"},
		"right to left":                {`["\u202eחשבונית 12\u202c","Ciao\u200b"]`, "חשבונית 12\n  Ciao"},
		"an item that shows nothing":   {`["Offerta, rivista","","\u200b \n","Ciao"]`, "Offerta, rivista\n  \"\"\n  \"\"\n  Ciao"},
		"not all strings":              {`["Offerta, rivista",1]`, `["Offerta, rivista",1]`},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			r := reviewCard(t, mailSpec(mailSchema), `{"subjects":`+tc.items+`,"send_at":"ora"}`)
			assertShown(t, r, "subjects: "+tc.want+"\nsend_at: ora", "")
		})
	}
	// Arguments that are a list are one value, printed the same way.
	assertShown(t, reviewCard(t, mailSpec(""), `["Offerta, rivista","Ciao"]`), "Offerta, rivista\n  Ciao", "")
}

// A secret list is masked before anything is printed, whatever its items hold.
func TestReviewCardMasksASecretListWithSpaces(t *testing.T) {
	t.Parallel()
	const args = `{"tokens":["s3cret, one","s3cret two"]}`
	items := reviewCard(t, mailSpec(`{"properties":{"tokens":{"items":{"type":"string","writeOnly":true}}}}`), args)
	assertShown(t, items, `tokens: ["••••","••••"]`, "s3cret")
	whole := reviewCard(t, mailSpec(`{"properties":{"tokens":{"type":"array","writeOnly":true}}}`), args)
	assertShown(t, whole, "tokens: ••••", "s3cret")
}

// The most subjects one permanent deletion names stay one line each, with their ids, and Telegram
// shows such a card whole.
func TestReviewCardOfTwentySubjectsFitsTelegram(t *testing.T) {
	t.Parallel()
	ids, subjects := make([]string, 20), make([]string, 20)
	for i := range subjects {
		ids[i], subjects[i] = "123456", "Offerta, rivista: "+strings.Repeat("lunga ", 10)
	}
	raw, err := json.Marshal(map[string][]string{"message_ids": ids, "subjects": subjects})
	if err != nil {
		t.Fatal(err)
	}
	r := reviewCard(t, mailSpec(""), string(raw))
	if lines := strings.Split(r.Presentation.Params["args"], "\n"); len(lines) != 21 {
		t.Fatalf("%d lines, want the ids on one and each subject on its own", len(lines))
	}
	if italian, whole := approvaltext.RenderItalian(r.Presentation, ""); !whole {
		t.Fatalf("Telegram cuts the card: %q", italian)
	}
}
