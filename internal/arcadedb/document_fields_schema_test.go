package arcadedb

import (
	"slices"
	"strings"
	"testing"
)

// A trigger body travels inside a single-quoted SQL literal, where a quote ends it and a line
// break is refused (docs: sql-triggers, "a literal line break inside a quoted string is not
// allowed").
func TestDocumentFieldsTriggerBodiesFitTheirLiteral(t *testing.T) {
	for _, tr := range documentFieldsTriggers() {
		if strings.ContainsAny(tr.code, "'\n") {
			t.Errorf("%s: body carries a quote or a line break: %s", tr.name, tr.code)
		}
	}
}

// isExtensionTrigger tells the extension's triggers, which write df_ext alone, from the projection's.
func isExtensionTrigger(tr documentFieldsTrigger) bool { return strings.HasPrefix(tr.name, "df_ext_") }

// triggerTarget is the type a trigger's body writes.
func triggerTarget(tr documentFieldsTrigger) string {
	if target := strings.Fields(tr.code)[1]; target != "$record.@rid" {
		return target
	}
	return tr.onType
}

// Each projection trigger writes the whole projection its target keeps: the review date on the
// document alone.
func TestDocumentFieldsTriggersCarryTheWholeProjection(t *testing.T) {
	triggers := documentFieldsTriggers()
	names := make([]string, 0, len(triggers))
	for _, tr := range triggers {
		names = append(names, tr.name)
		if isExtensionTrigger(tr) {
			continue
		}
		for _, p := range documentFieldsProjection {
			want := !p.documentOnly || triggerTarget(tr) == IndexedDocumentType
			if strings.Contains(tr.code, p.stamped+" = ") != want {
				t.Errorf("%s writes %s: %v, want %v", tr.name, p.stamped, !want, want)
			}
		}
		if !strings.Contains(tr.code, "df_stamped = true") {
			t.Errorf("%s does not raise the sentinel", tr.name)
		}
	}
	if !slices.IsSorted(names) || len(slices.Compact(slices.Clone(names))) != len(names) {
		t.Fatalf("trigger names %v: want unique and in the order ArcadeDB fires them", names)
	}
}

// The extension is written on a document's creation and on each update, and only when it differs,
// so its own write matches nothing.
func TestDocumentFieldsExtensionTriggers(t *testing.T) {
	var events []string
	for _, tr := range documentFieldsTriggers() {
		if !isExtensionTrigger(tr) {
			continue
		}
		events = append(events, tr.event)
		want := "UPDATE $record.@rid SET df_ext = " + extensionExpression + " WHERE df_ext IS NULL OR df_ext <> " + extensionExpression
		if tr.onType != IndexedDocumentType || tr.code != want {
			t.Errorf("%s on %s: %s", tr.name, tr.onType, tr.code)
		}
	}
	if !slices.Equal(events, []string{"CREATE", "UPDATE"}) {
		t.Fatalf("extension triggers fire on %v, want CREATE and UPDATE", events)
	}
}

// Every event on DocumentFields reaches both indexed types, one statement per body, and each
// indexed type stamps its own rows.
func TestDocumentFieldsTriggersCoverEveryTarget(t *testing.T) {
	reached := map[string]int{}
	for _, tr := range documentFieldsTriggers() {
		if strings.Count(tr.code, "UPDATE ") != 1 || strings.Contains(tr.code, ";") {
			t.Errorf("%s: want exactly one statement, got %s", tr.name, tr.code)
		}
		if !isExtensionTrigger(tr) {
			reached[tr.onType+" "+tr.event+" -> "+triggerTarget(tr)]++
		}
	}
	for _, target := range []string{documentPassageType, IndexedDocumentType} {
		for _, event := range []string{"CREATE", "UPDATE", "DELETE"} {
			if reached[DocumentFieldsType+" "+event+" -> "+target] != 1 {
				t.Errorf("DocumentFields %s does not reach %s exactly once", event, target)
			}
		}
		if reached[target+" UPDATE -> "+target] != 1 {
			t.Errorf("%s has no stamp of its own", target)
		}
		if reached[target+" CREATE -> "+target] != 1 {
			t.Errorf("%s has no stamp at its creation", target)
		}
	}
}

func TestDocumentFieldsSchemaIsIdempotent(t *testing.T) {
	for _, statement := range documentFieldsSchemaStatements() {
		if !strings.Contains(statement, "IF NOT EXISTS") {
			t.Errorf("not idempotent: %s", statement)
		}
	}
}

// A stamp targets its own row by RID: naming the type scans it, once per row CocoIndex writes.
func TestDocumentFieldsStampTargetsItsRow(t *testing.T) {
	for _, tr := range documentFieldsTriggers() {
		if tr.onType != DocumentFieldsType && !strings.HasPrefix(tr.code, "UPDATE $record.@rid SET ") {
			t.Errorf("%s does not target its row: %s", tr.name, tr.code)
		}
	}
}

func TestDocumentFieldsStampVersionFollowsTheBodies(t *testing.T) {
	v := DocumentFieldsStampVersion()
	if len(v) != 16 || v != DocumentFieldsStampVersion() {
		t.Fatalf("version %q: want 16 stable hex digits", v)
	}
	saved := documentFieldsProjection
	t.Cleanup(func() { documentFieldsProjection = saved })
	documentFieldsProjection = saved[:len(saved)-1]
	if DocumentFieldsStampVersion() == v {
		t.Fatal("a changed body kept the version: records stamped under it would not be stamped again")
	}
}
