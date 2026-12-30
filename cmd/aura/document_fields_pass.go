package main

import (
	"context"
	"time"

	"github.com/chetto1983/aura/internal/docfields"
)

// documentFieldsRunner is the pass a documentFieldsPass runs: *docfields.Store in production.
type documentFieldsRunner interface {
	RunPass(ctx context.Context, identityID string) (docfields.PassResult, error)
}

// documentFieldsPass suggests document fields for what one identity indexed since its last pass
// (spec decision 3 of docs/superpowers/specs/2026-10-18-document-fields-design.md). It runs under
// a runtimeTenantIngestionProcessor whose heat a change to the identity's objects warms: an
// identity with nothing new costs a schema read and the library's two signature reads, the
// due-documents query only every 5 minutes (internal/docfields/pass_gate.go), plus, until its
// library is complete, a mark read and up to two completion batches.
type documentFieldsPass struct {
	identityID string
	fields     documentFieldsRunner
	// wakes are the heats of the fill and of the pictures: only this pass makes a document due for them.
	wakes []*identityHeat
}

// documentFieldsWindow is how long a change to an identity's objects keeps its fields pass warm:
// the ingest indexes the file later, in another process that tells Aura nothing when it is done.
const documentFieldsWindow = 10 * time.Minute

// ProcessOnce counts the documents read and, while the library is completing without error, one
// more, so the processor keeps the identity warm for the next pass. A completion that fails waits
// for the sweep instead of failing every second.
func (p documentFieldsPass) ProcessOnce(ctx context.Context) (int, error) {
	result, err := p.fields.RunPass(ctx, p.identityID)
	processed := result.Documents
	if processed > 0 {
		for _, heat := range p.wakes {
			heat.Wake(p.identityID)
		}
	}
	if result.Completing && err == nil {
		processed++
	}
	return processed, err
}
