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

// A list of objects, such as the messages a deletion names by ID and subject, prints each member on
// a line of its own under the number of its item. A value is one line whatever it holds, so none
// reads as another member or another item.
func TestReviewCardPrintsAListOfObjectsByMember(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct{ items, want string }{
		"one item":        {`[{"id":"12","subject":"Offerta, rivista"}]`, "id: 12\n  subject: Offerta, rivista"},
		"several":         {`[{"id":"12","subject":"Ciao"},{"id":"13","subject":"A: b"}]`, "1. id: 12\n     subject: Ciao\n  2. id: 13\n     subject: A: b"},
		"a forged item":   {`[{"id":"12","subject":"Ciao\n2. id: 99"},{"id":"13"}]`, "1. id: 12\n     subject: Ciao 2. id: 99\n  2. id: 13"},
		"a forged name":   {`[{"a: b\nc":"x"}]`, "a:b c: x"},
		"other values":    {`[{"n":1.50,"on":true,"none":null,"to":["a b"],"at":{"x":"<y>"}}]`, "n: 1.50\n  on: true\n  none: null\n  to: [\"a b\"]\n  at: {\"x\":\"<y>\"}"},
		"nothing to show": {`[{"subject":"\u200b"},{"subject":""}]`, "1. subject: \"\"\n  2. subject: \"\""},
		"an empty object": {`[{"id":"12"},{}]`, `[{"id":"12"},{}]`},
		"not all objects": {`[{"id":"12"},"13"]`, `[{"id":"12"},"13"]`},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			r := reviewCard(t, mailSpec(mailSchema), `{"messages":`+tc.items+`,"confirm":true}`)
			assertShown(t, r, "messages: "+tc.want+"\nconfirm: true", "")
		})
	}
	secret := mailSpec(`{"properties":{"logins":{"items":{"properties":{"password":{"type":"string","writeOnly":true}}}}}}`)
	r := reviewCard(t, secret, `{"logins":[{"user":"ann","password":"s3cret"},{"user":"bea","password":["s3cret"]}]}`)
	assertShown(t, r, "logins: 1. user: ann\n     password: ••••\n  2. user: bea\n     password: ••••", "s3cret")
}

// The most messages one deletion for good names stay two lines each, the ID and the subject, and
// Telegram shows such a card whole.
func TestReviewCardOfTwentyMessagesFitsTelegram(t *testing.T) {
	t.Parallel()
	messages := make([]map[string]string, 20)
	for i := range messages {
		messages[i] = map[string]string{"message_id": "123456", "subject": "Offerta, rivista: " + strings.Repeat("lunga ", 10)}
	}
	raw, err := json.Marshal(map[string]any{"messages": messages, "confirm": true})
	if err != nil {
		t.Fatal(err)
	}
	r := reviewCard(t, mailSpec(""), string(raw))
	if lines := strings.Split(r.Presentation.Params["args"], "\n"); len(lines) != 41 {
		t.Fatalf("%d lines, want two for each message and one for confirm", len(lines))
	}
	if italian, whole := approvaltext.RenderItalian(r.Presentation, ""); !whole {
		t.Fatalf("Telegram cuts the card: %q", italian)
	}
}
