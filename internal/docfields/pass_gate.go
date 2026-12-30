package docfields

import (
	"context"
	"fmt"
	"time"

	"github.com/chetto1983/aura/internal/arcadedb"
)

// dueReadEvery bounds how long the pass trusts an unchanged signature. A document re-indexed late
// under an older stamp changes neither the count nor the maximum; this read is what finds it.
const dueReadEvery = 5 * time.Minute

// librarySignature is what the pass reads before its due read: the documents and the newest stamp.
// count(*) is about 1 ms. The newest stamp is read over a subquery, a scan: max() of the type itself
// answered from the indexed_at index the triggers create, over its deleted entries too, 1.3 s with 80 of
// 20,000 documents left against 1-2 ms, and a scan of 40,000 living ones is about 100 ms (measured
// 2026-12-30 on 26.12.1).
type librarySignature struct {
	documents   int
	lastIndexed string
}

// quietRecord is the signature after the identity's last pass that left nothing due, and when the
// pass read it.
type quietRecord struct {
	signature librarySignature
	at        time.Time
}

// readLibrarySignature and readDocumentsDue are the pass's two reads; a test replaces them to make
// the first fail or to count the second.
var (
	readLibrarySignature = librarySignatureOf
	readDocumentsDue     = documentsDue
)

func librarySignatureOf(ctx context.Context, c *arcadedb.Client) (librarySignature, error) {
	counted, err := c.Query(ctx, "SELECT count(*) AS n FROM "+arcadedb.IndexedDocumentType, nil)
	if err != nil {
		return librarySignature{}, err
	}
	newest, err := c.Query(ctx, "SELECT max(indexed_at) AS m FROM (SELECT indexed_at FROM "+arcadedb.IndexedDocumentType+")", nil)
	if err != nil {
		return librarySignature{}, err
	}
	var sig librarySignature
	if len(counted) > 0 {
		n, ok := counted[0]["n"].(float64)
		if !ok {
			return librarySignature{}, fmt.Errorf("count of indexed documents is %T", counted[0]["n"])
		}
		sig.documents = int(n)
	}
	if len(newest) > 0 {
		sig.lastIndexed = str(newest[0]["m"])
	}
	return sig, nil
}

// quiet reports whether the identity's library still has the signature its last quiet pass
// recorded, recorded less than dueReadEvery ago. A record dated after the clock, as after the clock
// was stepped back, is not trusted.
func (s *Store) quiet(identityID string, sig librarySignature) bool {
	s.mu.Lock()
	record, ok := s.quietAt[identityID]
	s.mu.Unlock()
	if !ok || record.signature != sig {
		return false
	}
	age := s.now().Sub(record.at)
	return age >= 0 && age < dueReadEvery
}

func (s *Store) recordQuiet(identityID string, sig librarySignature) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.quietAt[identityID] = quietRecord{signature: sig, at: s.now()}
}

func (s *Store) forgetQuiet(identityID string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.quietAt, identityID)
}
