//go:build db_integration || crm_oracle

package crmtest

import (
	"reflect"
	"testing"
)

func TestPairsNameOursAsRecorded(t *testing.T) {
	pairs := NewPairs()
	// We refused what they took: their second record is our first.
	pairs.Bind(map[string]any{"id": "<id 2>", "url": "x/<id 2>"}, map[string]any{"id": "<id 1>", "url": "x/<id 1>"})
	pairs.BindRows(
		[]any{
			map[string]any{"table": "notes", "id": "<id 2>"},
			map[string]any{"table": "noteables", "id": "<noteables 4>", "after": map[string]any{"of": "<id 2>"}},
		},
		[]any{
			map[string]any{"table": "tags", "id": "<id 7>"},
			map[string]any{"table": "notes", "id": "<id 1>"},
			map[string]any{"table": "noteables", "id": "<noteables 1>"},
		})
	got := pairs.Recorded([]any{"<id 1>", "<id 1> <noteables 1>", "<id 7>", "<step 1 0000-00-00>", 3})
	if want := []any{"<id 2>", "<id 2> <noteables 4>", "<our id 7>", "<step 1 0000-00-00>", 3}; !reflect.DeepEqual(got, want) {
		t.Errorf("ours are named %v, want %v", got, want)
	}
	if got := pairs.Ours(t, map[string]any{"id": "<id 2>"}); !reflect.DeepEqual(got, map[string]any{"id": "<id 1>"}) {
		t.Errorf("a recorded argument is sent as %v", got)
	}

	// Once bound, neither side of a pair is taken by another.
	pairs.Bind([]any{"<id 2>", "<id 3>"}, []any{"<id 8>", "<id 1>"})
	if got := pairs.Recorded([]any{"<id 1>", "<id 8>"}); !reflect.DeepEqual(got, []any{"<id 2>", "<our id 8>"}) {
		t.Errorf("a second pair broke the first: %v", got)
	}
	// Texts that differ in more than their marks say nothing of them.
	pairs.Bind("a <id 5>", "b <id 6>")
	if got := pairs.Recorded("<id 6>"); got != "<our id 6>" {
		t.Errorf("two different texts made the pair %v", got)
	}
}
