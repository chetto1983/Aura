package crmdb

import (
	"slices"
	"testing"
)

// What the service uses must never be on the list of what it drops.
func TestNoTableInUseIsDropped(t *testing.T) {
	going := unusedTables()
	if len(going) != 66 || slices.Contains(going, "") {
		t.Fatalf("%d tables are read from the migration, want 66: %q", len(going), going)
	}
	for _, table := range keptTables() {
		if slices.Contains(going, table) {
			t.Errorf("%s is used, and dropped", table)
		}
	}
}
