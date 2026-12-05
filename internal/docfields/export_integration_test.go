//go:build arcadedb_integration

package docfields

// The external live tests reach a disposable database through these: the trash contract, and
// document_search on the real store.
var (
	LiveStore     = liveStore
	OfficeLibrary = officeLibrary
	DocID         = docID
)
