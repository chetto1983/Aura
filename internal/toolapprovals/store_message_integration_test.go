//go:build db_integration

package toolapprovals

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"
)

// The record tells a call that is not a message from a message with nothing to edit, through every
// read: a nil that came back empty would put "Invia" on a deletion.
func TestMessageFieldsRoundTrip(t *testing.T) {
	f := newFixture(t)
	for i, fields := range [][]string{nil, {}, {"subject", "body"}} {
		in := f.input(4, i, "call")
		in.ToolCallID += string(rune('a' + i))
		in.ExecuteArgs = json.RawMessage(`{"to":"me@example.com","subject":"Offerta","body":"Buongiorno"}`)
		in.MessageFields = fields
		if rec := f.insert(in); !reflect.DeepEqual(rec.MessageFields, fields) {
			t.Errorf("open: %#v, want %#v", rec.MessageFields, fields)
		}
		headings, err := f.store.Titles(f.ctx, f.owner, []string{in.PauseToken})
		if err != nil {
			t.Fatal(err)
		}
		want := Heading{Title: in.Title, Recipients: in.Recipients, MessageFields: fields}
		if len(fields) > 0 {
			want.Subject = "Offerta"
		}
		if got := headings[in.PauseToken]; !reflect.DeepEqual(got, want) {
			t.Errorf("heading = %#v, want %#v", got, want)
		}
	}
	records, err := f.store.Decided(f.ctx, f.owner, f.conv, 4)
	if err != nil || len(records) != 3 || records[0].MessageFields != nil || records[1].MessageFields == nil || len(records[2].MessageFields) != 2 {
		t.Fatalf("records of the turn = %+v, %v", records, err)
	}
}

// A record written before migration 0195 has no fields and no edits, and reads as it did.
func TestARecordFromBeforeTheMessageFieldsIsNotAMessage(t *testing.T) {
	f := newFixture(t)
	in := f.input(4, 0, "old")
	f.insert(in)
	f.exec(f.owner, `UPDATE aura.tool_approvals SET message_fields = DEFAULT, operator_edits = DEFAULT WHERE pause_token = $1`, in.PauseToken)
	headings, err := f.store.Titles(f.ctx, f.owner, []string{in.PauseToken})
	if err != nil || headings[in.PauseToken].MessageFields != nil || headings[in.PauseToken].Subject != "" {
		t.Fatalf("heading = %#v, %v; want no message", headings[in.PauseToken], err)
	}
}

// The subject is the first field the person may change, on one line of at most 120 characters, with
// nothing in it that no surface shows.
func TestHeadingSubjectIsOneLine(t *testing.T) {
	f := newFixture(t)
	for name, c := range map[string]struct {
		args   map[string]any
		fields []string
		want   string
	}{
		"the first field, not the first argument": {map[string]any{"body": "testo", "subject": "Offerta"}, []string{"subject", "body"}, "Offerta"},
		"a reply's text":           {map[string]any{"body": "Buongiorno Anna,\n\n\tin allegato  l'offerta"}, []string{"body"}, "Buongiorno Anna, in allegato l'offerta"},
		"direction overrides":      {map[string]any{"subject": "Conto \u202egpj.exe\u202c\u2066 ok\u200b"}, []string{"subject"}, "Conto gpj.exe ok"},
		"line separators, a bell":  {map[string]any{"subject": "uno\u2028due\u0085tre\u0007"}, []string{"subject"}, "uno due tre"},
		"5000 characters":          {map[string]any{"subject": strings.Repeat("è", 5000)}, []string{"subject"}, strings.Repeat("è", 119) + "…"},
		"exactly 120":              {map[string]any{"subject": strings.Repeat("🙂", 120)}, []string{"subject"}, strings.Repeat("🙂", 120)},
		"what markup would escape": {map[string]any{"subject": `R&D <"bozza"> 'x'`}, []string{"subject"}, `R&D <"bozza"> 'x'`},
		"cut by the query":         {map[string]any{"subject": "Offerta" + strings.Repeat(" ", 600) + "scaduta"}, []string{"subject"}, "Offerta …"},
		"500 characters, whole":    {map[string]any{"subject": "Offerta" + strings.Repeat(" ", 486) + "scaduta"}, []string{"subject"}, "Offerta scaduta"},
		"only invisible":           {map[string]any{"subject": "\u200b\u202e\n"}, []string{"subject"}, ""},
		"nothing to edit":          {map[string]any{"subject": "Offerta"}, []string{}, ""},
	} {
		t.Run(name, func(t *testing.T) {
			raw, err := json.Marshal(c.args)
			if err != nil {
				t.Fatal(err)
			}
			in := f.input(4, 0, "call")
			in.ExecuteArgs, in.MessageFields = raw, c.fields
			f.exec(f.owner, `DELETE FROM aura.tool_approvals WHERE conversation_id = $1`, f.conv)
			f.insert(in)
			headings, err := f.store.Titles(f.ctx, f.owner, []string{in.PauseToken})
			if err != nil || headings[in.PauseToken].Subject != c.want {
				t.Errorf("subject = %q, %v; want %q", headings[in.PauseToken].Subject, err, c.want)
			}
		})
	}
}
