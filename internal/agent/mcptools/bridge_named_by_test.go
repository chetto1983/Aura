package mcptools

import (
	"maps"
	"testing"
)

// A server says which argument names in words what an id stands for; anything but an object of names,
// and any tool that is not Destructive, declares nothing, so the card shows the ids.
func TestBridgeCopiesTheNamesOfIDs(t *testing.T) {
	for raw, want := range map[string]map[string]string{
		`{"named_by":{"message_id":"original_subject"}}`:             {"message_id": "original_subject"},
		`{"named_by":{"folder_id":"folder","account_id":"account"}}`: {"folder_id": "folder", "account_id": "account"},
		`{"named_by":{}}`:                             {},
		`{}`:                                          nil,
		`{"named_by":"original_subject"}`:             nil,
		`{"named_by":["message_id"]}`:                 nil,
		`{"named_by":{"message_id":7}}`:               nil,
		`{"named_by":{"message_id":" "}}`:             nil,
		`{"named_by":{"":"subject"}}`:                 nil,
		`{"named_by":{"message_id":"message_id"}}`:    nil,
		`{"named_by":{"a_id":"a","message_id":null}}`: nil,
	} {
		if got := bridgeOne(t, messageTool(t, sendsAnnotation(), raw)).NamedBy; !maps.Equal(got, want) {
			t.Errorf("%s: %v, want %v", raw, got, want)
		}
	}
}
