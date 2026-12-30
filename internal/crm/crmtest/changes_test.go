//go:build db_integration || crm_oracle

package crmtest

import (
	"encoding/json"
	"fmt"
	"reflect"
	"testing"
	"time"
)

const (
	knownID = "01mawjs8hv5z87349avvwrjj0p"
	madeID  = "01mawk0000000000000000000a"
	otherID = "01mawk0000000000000000000b"
	run     = "0a11ce00-0000-4000-8000-000000000001"
	batch   = "7c9e6679-7425-40de-944b-e07fc1f90ae7"
)

func TestNamesMarkWhatIsNew(t *testing.T) {
	names := NewNames("('" + knownID + "')")
	names.Know(`{"run": "turn-` + run + `"}`)
	first := time.Date(2026, 12, 27, 21, 4, 5, 400, time.UTC)
	names.Step(first, first.Add(time.Second))
	marked := names.Mark(map[string]any{
		"b_url": "http://127.0.0.1/companies/" + otherID, "a": []any{madeID, knownID, json.Number("10.0"), nil},
		"c": "2026-12-27T21:04:05.000000Z", "d": "2026-12-27 21:04:04", "e": "turn-" + run + " " + batch,
		"f": "2026-12-27T22:04:06+01:00", "h": "2026-12-27T21:04:05.120000Z", "g": "eyJpdiI6IkE9PSJ9 x",
	})
	want := map[string]any{
		"b_url": "http://127.0.0.1/companies/<id 2>", "a": []any{"<id 1>", knownID, json.Number("10.0"), nil},
		"c": "<now 0000-00-00T00:00:00.000000Z>", "d": "2026-12-27 21:04:04", "e": "turn-" + run + " <uuid 1>",
		"f": "<now 0000-00-00T00:00:00+01:00>", "h": "<now 0000-00-00T00:00:00.120000Z>", "g": "<encrypted> x",
	}
	if !reflect.DeepEqual(marked, want) {
		t.Errorf("marked %v\nwant   %v", marked, want)
	}

	names.Step(first.Add(3*time.Second), first.Add(4*time.Second))
	if got := names.Mark("2026-12-27T21:04:05 " + madeID); got != "<step 1 0000-00-00T00:00:00> <id 1>" {
		t.Errorf("a time and an id of the first step are %v in the second", got)
	}
	if got := names.Unmark(t, map[string]any{"id": "<id 2>", "ids": []any{"<id 1>"}}); !reflect.DeepEqual(got, map[string]any{"id": otherID, "ids": []any{madeID}}) {
		t.Errorf("the marks are read as %v", got)
	}
}

// What a file brings: the two forms of an upload's name, the name in the bucket, and the two lives of a link.
func TestNamesMarkFiles(t *testing.T) {
	const theirs, object = "01MAXWS000000000000000000A.01MAWK000000000000000000AB.a-b.pdf", "01MAWK000000000000000000AC"
	names := NewNames("")
	at := time.Date(2026, 12, 27, 21, 4, 5, 0, time.UTC)
	names.Step(at, at.Add(time.Second))
	link := func(path string, life time.Duration) string {
		return fmt.Sprintf("http://crm.test/%s?expires=%d&signature=%064x", path, at.Add(life).Unix(), 7)
	}
	marked := names.Mark(map[string]any{
		"a": theirs, "b": batch + ".pdf", "c": "uploads/" + batch + "/" + object + ".pdf",
		"d": link("media/"+batch, 30*time.Minute), "e": link("mcp/uploads/"+theirs, 5*time.Minute), "f": "2026-12-27T21:09:05+00:00", "g": "an example is " + object,
	})
	want := map[string]any{
		"a": "<upload 1>", "b": "<upload 2>", "c": "uploads/<uuid 1>/<object 1>.pdf",
		"d": "http://crm.test/media/<uuid 1>?expires=<now+1800>&signature=<signature>",
		"e": "http://crm.test/mcp/uploads/<upload 1>?expires=<now+300>&signature=<signature>", "f": "<now+300 0000-00-00T00:00:00+00:00>",
		"g": "an example is " + object,
	}
	if !reflect.DeepEqual(marked, want) {
		t.Errorf("marked %v\nwant   %v", marked, want)
	}

	links := Links{}
	links.Learn(link("media/"+batch, time.Minute))
	filled := links.Fill(t, "GET /media/"+batch+"?expires=<expires>&signature=<another signature>")
	if want := fmt.Sprintf("GET /media/%s?expires=%d&signature=%063x0", batch, at.Add(time.Minute).Unix(), 0); filled != want {
		t.Errorf("a link is filled as %v, want %s", filled, want)
	}
}

func TestChanges(t *testing.T) {
	before, after := Snapshot{}, Snapshot{}
	for _, table := range Tables {
		before[table], after[table] = map[string]string{}, map[string]string{}
	}
	before["companies"][knownID] = `{"id":"` + knownID + `","name":"Prima","email_count":0,"deleted_at":null}`
	after["companies"][knownID] = `{"id":"` + knownID + `","name":"Dopo","email_count":0,"deleted_at":"2026-12-27T21:04:05"}`
	before["noteables"]["7"] = `{"id":7,"note_id":"` + knownID + `","created_at":null}`
	after["noteables"]["9"], after["noteables"]["10"] = `{"id":9,"note_id":"`+madeID+`"}`, `{"id":10,"note_id":"`+otherID+`"}`
	// The later id has the content that comes first.
	after["custom_field_values"][madeID] = `{"id":"` + madeID + `","text_value":"b","json_value":null}`
	after["custom_field_values"][otherID] = `{"id":"` + otherID + `","text_value":"a"}`

	names := NewNames(knownID)
	at := time.Date(2026, 12, 27, 21, 4, 5, 0, time.UTC)
	names.Step(at, at)
	got := Changes(t, before, after, names)
	want := []Change{
		{Table: "companies", Change: Altered, ID: knownID, Before: map[string]any{"name": "Prima", "deleted_at": nil}, After: map[string]any{"name": "Dopo", "deleted_at": "<now 0000-00-00T00:00:00>"}},
		{Table: "noteables", Change: Deleted, ID: int64(7), Before: map[string]any{"note_id": knownID}},
		{Table: "noteables", Change: Created, ID: "<noteables 1>", After: map[string]any{"note_id": "<id 1>"}},
		{Table: "noteables", Change: Created, ID: "<noteables 2>", After: map[string]any{"note_id": "<id 2>"}},
		{Table: "custom_field_values", Change: Created, ID: "<id 2>", After: map[string]any{"text_value": "a"}},
		{Table: "custom_field_values", Change: Created, ID: "<id 1>", After: map[string]any{"text_value": "b"}},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("changes %v\nwant    %v", got, want)
	}

	delete(before["noteables"], "7")
	gone := Changes(t, after, before, names)
	if last := gone[len(gone)-3]; last.ID != "<noteables 2>" || last.Change != Deleted {
		t.Errorf("a link of the scenario's own, taken away, is %v", last)
	}
}
