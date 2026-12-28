//go:build arcadedb_integration

package docfields

import (
	"context"
	"testing"
)

// The external live tests reach a disposable database through these: the trash contract, and
// document_search on the real store.
var (
	LiveStore     = liveStore
	OfficeLibrary = officeLibrary
	DocID         = docID
)

// OfficePaper adds to the office library a paper nobody labelled: its third document is a note, which no
// fill reads.
func OfficePaper(t *testing.T, s *Store, identityID, key string) {
	t.Helper()
	c, err := s.tenants.For(context.Background(), identityID)
	if err != nil {
		t.Fatal(err)
	}
	indexDocument(t, c, key, "2026-10-18 13:00:00.000", "Una lettera")
}
