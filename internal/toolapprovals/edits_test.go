package toolapprovals

import (
	"encoding/json"
	"errors"
	"reflect"
	"strings"
	"testing"
)

// mailRecord is a mail's record as a park leaves it, its arguments printed as jsonb prints them.
func mailRecord(args string) Record {
	return Record{ExecuteArgs: json.RawMessage(args), MessageFields: []string{"subject", "body"}}
}

const mailArgs = `{"n": 12345678901234567890, "to": ["anna@example.com"], "pin": "1234", "body": "Buon\u200bgiorno <Anna> & \"C.\"\n", "when": 1.50, "subject": "Offerta"}`

func TestApplyEditsChangesOnlyWhatWasEdited(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		edits   map[string]string
		changed map[string]string
	}{
		"one field":        {map[string]string{"subject": "Offerta 2"}, map[string]string{"subject": "Offerta 2"}},
		"two fields":       {map[string]string{"subject": "Offerta 2", "body": "Ciao\n"}, map[string]string{"subject": "Offerta 2", "body": "Ciao\n"}},
		"an equal value":   {map[string]string{"subject": "Offerta", "body": "Ciao"}, map[string]string{"body": "Ciao"}},
		"the same text":    {map[string]string{"subject": "Offerta", "body": "Buon\u200bgiorno <Anna> & \"C.\"\n"}, nil},
		"nothing":          {nil, nil},
		"a zero width":     {map[string]string{"body": "Buongiorno <Anna> & \"C.\"\n"}, map[string]string{"body": "Buongiorno <Anna> & \"C.\"\n"}},
		"a trailing line":  {map[string]string{"body": "Buon\u200bgiorno <Anna> & \"C.\""}, map[string]string{"body": "Buon\u200bgiorno <Anna> & \"C.\""}},
		"escapes and tags": {map[string]string{"body": "a\\u0000 \u2028 </b> \"q\" \t🙂\r\n"}, map[string]string{"body": "a\\u0000 \u2028 </b> \"q\" \t🙂\r\n"}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			got, err := ApplyEdits(mailRecord(mailArgs), c.edits)
			if err != nil || !reflect.DeepEqual(got.Changed, c.changed) {
				t.Fatalf("changed = %v, %v; want %v", got.Changed, err, c.changed)
			}
			if was := map[string]string{"subject": "Offerta", "body": "Buon\u200bgiorno <Anna> & \"C.\"\n"}; !reflect.DeepEqual(got.Was, was) {
				t.Errorf("was = %v, want the call's own texts, %v", got.Was, was)
			}
			var before, after map[string]json.RawMessage
			if json.Unmarshal([]byte(mailArgs), &before) != nil || json.Unmarshal(got.Args, &after) != nil || len(after) != len(before) {
				t.Fatalf("arguments = %s", got.Args)
			}
			for field, raw := range after {
				want, edited := c.changed[field]
				var text string
				switch {
				case edited:
					if json.Unmarshal(raw, &text) != nil || text != want {
						t.Errorf("%s = %s, want %q", field, raw, want)
					}
				case string(raw) != string(before[field]):
					t.Errorf("%s = %s, was %s; nobody edited it", field, raw, before[field])
				}
			}
		})
	}
}

// One refused field refuses the edit whole, and the error names the field, never its value.
func TestApplyEditsRefuses(t *testing.T) {
	t.Parallel()
	const secret = "testo-riservato"
	for name, c := range map[string]struct {
		edits map[string]string
		want  EditError
	}{
		"a field the record does not list": {map[string]string{"html_body": secret}, EditError{"html_body", EditNotEditable}},
		"a recipient":                      {map[string]string{"to": secret}, EditError{"to", EditNotEditable}},
		"a writeOnly field":                {map[string]string{"pin": secret}, EditError{"pin", EditNotEditable}},
		"a field in another case":          {map[string]string{"Body": secret}, EditError{"Body", EditNotEditable}},
		"a good one beside a bad one":      {map[string]string{"body": secret, "to": secret}, EditError{"to", EditNotEditable}},
		"empty":                            {map[string]string{"body": ""}, EditError{"body", EditEmpty}},
		"blank":                            {map[string]string{"body": " \n\t\u00a0"}, EditError{"body", EditEmpty}},
		"nothing a card shows":             {map[string]string{"body": "\u200b\u202e "}, EditError{"body", EditEmpty}},
		"a NUL":                            {map[string]string{"body": secret + "\x00"}, EditError{"body", EditNotText}},
		"not UTF-8":                        {map[string]string{"body": secret + "\xff"}, EditError{"body", EditNotText}},
		"too long":                         {map[string]string{"subject": "Ciao", "body": strings.Repeat("a", maxEditedArgsBytes)}, EditError{"body", EditTooLong}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			edit, err := ApplyEdits(mailRecord(mailArgs), c.edits)
			refused, ok := errors.AsType[*EditError](err)
			if !ok || *refused != c.want || !errors.Is(err, ErrInvalidEdit) || !reflect.DeepEqual(edit, Edit{}) {
				t.Fatalf("ApplyEdits = %+v, %v; want only %+v", edit, err, c.want)
			}
			if strings.Contains(err.Error(), secret) {
				t.Errorf("the error holds the text: %v", err)
			}
		})
	}
	for name, fields := range map[string][]string{"a call that is no message": nil, "a message with nothing to edit": {}} {
		rec := mailRecord(mailArgs)
		rec.MessageFields = fields
		if _, err := ApplyEdits(rec, map[string]string{"body": secret}); !errors.Is(err, ErrInvalidEdit) {
			t.Errorf("%s: err = %v, want it refused", name, err)
		}
	}
}

// The bound is on the arguments as one JSON object, to the byte; an HTML text is not counted at the
// size of its escapes.
func TestApplyEditsBoundsTheWholeArguments(t *testing.T) {
	t.Parallel()
	const shell = `{"body":"","to":"a@x.it"}`
	rec := mailRecord(`{"to": "a@x.it", "body": "b"}`)
	rec.MessageFields = []string{"body"}
	for name, unit := range map[string]string{"plain": "a", "HTML": "<"} {
		body := strings.Repeat(unit, maxEditedArgsBytes-len(shell))
		edit, err := ApplyEdits(rec, map[string]string{"body": body})
		if err != nil || len(edit.Args) != maxEditedArgsBytes {
			t.Errorf("%s: %d bytes, %v; want exactly %d let through", name, len(edit.Args), err, maxEditedArgsBytes)
		}
		if _, err = ApplyEdits(rec, map[string]string{"body": body + unit}); !errors.Is(err, ErrInvalidEdit) {
			t.Errorf("%s: one byte more: %v, want it refused", name, err)
		}
	}
}

func TestParseEdits(t *testing.T) {
	t.Parallel()
	for raw, want := range map[string]map[string]string{
		``:     nil,
		`null`: nil,
		`{}`:   {},
		`{"subject":"a\u00e8 \"b\"","body":"\ud83d\ude42\n"}`: {"subject": `aè "b"`, "body": "🙂\n"},
	} {
		if got, err := ParseEdits(json.RawMessage(raw)); err != nil || !reflect.DeepEqual(got, want) {
			t.Errorf("ParseEdits(%s) = %v, %v; want %v", raw, got, err, want)
		}
	}
	for raw, want := range map[string]EditError{
		`["body"]`:                     {"", EditNotText},
		`"body"`:                       {"", EditNotText},
		`{"body":null}`:                {"body", EditNotText},
		`{"body":7}`:                   {"body", EditNotText},
		`{"body":{"text":"b"}}`:        {"body", EditNotText},
		`{"body":["b"]}`:               {"body", EditNotText},
		`{"body":"a\u0000"}`:           {"body", EditNotText},
		`{"body":"\ud83d"}`:            {"body", EditNotText},
		"{\"body\":\"a\xff\"}":         {"body", EditNotText},
		"{\"bo\xffdy\":\"a\"}":         {"", EditNotText},
		`{"body":"a","body":"b"}`:      {"body", EditRepeated},
		`{"body":"a","Body":"b"}`:      {"Body", EditRepeated},
		`{"body":"a","\u0062ody":"b"}`: {"body", EditRepeated},
	} {
		got, err := ParseEdits(json.RawMessage(raw))
		if refused, ok := errors.AsType[*EditError](err); !ok || *refused != want || got != nil {
			t.Errorf("ParseEdits(%s) = %v, %v; want only %+v", raw, got, err, want)
		}
	}
}
