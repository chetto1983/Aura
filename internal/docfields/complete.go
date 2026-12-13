package docfields

import (
	"context"
	"log/slog"

	"github.com/chetto1983/aura/internal/arcadedb"
)

// completeBatchesPerTick bounds the completion's share of a pass: at 1 s per tick and about 150 ms
// a batch, 128,000 documents complete in four to five minutes and ArcadeDB spends at most 0.3 s of
// each second on it (measured 2026-12-13).
const completeBatchesPerTick = 2

// runCompleteBatch runs one batch of the completion; a test replaces it to make a batch fail.
var runCompleteBatch = (*arcadedb.Client).CompleteDocumentFields

// completeLibrary completes, a few batches per pass, the rows written before the current triggers,
// so the first request after an update never waits on them. Each batch holds the identity's lock,
// so an operator's edit waits at most one batch.
func (s *Store) completeLibrary(ctx context.Context, identityID string) error {
	if s.state(identityID) == schemaComplete {
		return nil
	}
	c, err := s.client(ctx, identityID)
	if err != nil {
		return err
	}
	complete, err := s.stored(ctx, identityID, c)
	if err != nil || complete || s.state(identityID) != schemaReady {
		return err
	}
	for range completeBatchesPerTick {
		unlock := lockIdentity(identityID)
		done, err := runCompleteBatch(c, ctx)
		unlock()
		if err != nil {
			return err
		}
		if done {
			s.advance(identityID, schemaReady, schemaComplete)
			slog.Info("document library complete", "identity", identityID, "triggers", arcadedb.DocumentFieldsStampVersion())
			return nil
		}
	}
	return nil
}

// stored reports whether the identity's library reads what is stored, reading the mark until it is.
func (s *Store) stored(ctx context.Context, identityID string, c *arcadedb.Client) (bool, error) {
	switch s.state(identityID) {
	case schemaComplete:
		return true, nil
	case schemaReady:
	default:
		return false, nil
	}
	complete, err := c.DocumentFieldsComplete(ctx)
	if err != nil || !complete {
		return false, err
	}
	s.advance(identityID, schemaReady, schemaComplete)
	return true, nil
}
