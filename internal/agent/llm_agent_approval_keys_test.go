package agent

import (
	"encoding/json"
	"testing"
)

// repeatedKey finds two keys of one object, at any depth, that encoding/json decodes into the
// same field: equal under its case folding (bytes.EqualFold, Unicode included), or written twice.
// The same key in two different objects, or inside a string, is no repeat.
func TestRepeatedKeyFoldsAsEncodingJSONDoes(t *testing.T) {
	t.Parallel()
	for raw, want := range map[string][2]string{
		`{"action":"run_now","Action":"cancel"}`:              {"action", "Action"},
		`{"name":"a","name":"b"}`:                             {"name", "name"},
		`{"a":{"b":[1,{"x":1,"X":2}]}}`:                       {"x", "X"},
		`{"kind":"a","Kind":"b"}`:                             {"kind", "Kind"}, // U+212A KELVIN SIGN folds to k
		`{"task_id":"t","TASK_ID":"u"}`:                       {"task_id", "TASK_ID"},
		`[{"ok":1},{"ok":2,"OK":3}]`:                          {"ok", "OK"},
		`{"a":1,"b":{"a":2},"c":[{"a":3}]}`:                   {},
		`{"action":"cancel","note":"\"Action\":\"run_now\""}`: {},
		`{"ab":1,"a_b":2,"AB_":3}`:                            {},
	} {
		earlier, later, found := repeatedKey(json.RawMessage(raw))
		if found != (want[0] != "") || earlier != want[0] || later != want[1] {
			t.Errorf("repeatedKey(%s) = %q, %q, %v; want %q", raw, earlier, later, found, want)
		}
	}
}
