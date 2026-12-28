//go:build arcadedb_integration

package docfields

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/chetto1983/aura/internal/arcadedb"
)

// countDueReads counts the pass's due reads for the rest of the test.
func countDueReads(t *testing.T) *int {
	t.Helper()
	saved := readDocumentsDue
	t.Cleanup(func() { readDocumentsDue = saved })
	n := new(int)
	readDocumentsDue = func(ctx context.Context, c *arcadedb.Client, limit int) ([]DocumentText, error) {
		*n++
		return saved(ctx, c, limit)
	}
	return n
}

// fixClock makes the store's clock read the returned pointer's time.
func fixClock(s *Store, at time.Time) *time.Time {
	now := &at
	s.now = func() time.Time { return *now }
	return now
}

func runPass(t *testing.T, s *Store, ctx context.Context, id string) PassResult {
	t.Helper()
	result, err := s.RunPass(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	return result
}

// quietLibrary is a library with one document that a pass has read, so the next pass reads nothing.
func quietLibrary(t *testing.T) (*Store, context.Context, string, *arcadedb.Client, *int) {
	t.Helper()
	s, ctx, id, c := indexedLibrary(t)
	indexDocument(t, c, "chat/a.pdf", "2026-12-18 10:00:00.000", "una nota")
	reads := countDueReads(t)
	if r := runPass(t, s, ctx, id); r.Documents != 1 || *reads != 1 {
		t.Fatalf("first pass: %+v after %d due reads, want one document from one read", r, *reads)
	}
	return s, ctx, id, c, reads
}

func TestPassSkipsTheDueReadWhileTheLibraryIsUnchanged(t *testing.T) {
	s, ctx, id, _, reads := quietLibrary(t)
	for range 2 {
		if r := runPass(t, s, ctx, id); r.Documents != 0 {
			t.Fatalf("a pass over an unchanged library read %+v", r)
		}
	}
	if *reads != 1 {
		t.Fatalf("%d due reads, want the first pass's alone", *reads)
	}
}

func TestPassReadsAgainWhenTheLibraryChanges(t *testing.T) {
	for _, tc := range []struct {
		name   string
		change func(t *testing.T, c *arcadedb.Client)
		want   int
	}{
		{"new document", func(t *testing.T, c *arcadedb.Client) {
			indexDocument(t, c, "chat/b.pdf", "2026-12-18 10:00:01.000", "un'altra nota")
		}, 1},
		{"re-indexed document", func(t *testing.T, c *arcadedb.Client) {
			indexDocument(t, c, "chat/a.pdf", "2026-12-18 10:00:02.000", "una nota rivista")
		}, 1},
		{"deleted document", func(t *testing.T, c *arcadedb.Client) {
			if _, err := c.Command(context.Background(), "DELETE FROM IndexedDocument WHERE source_key = 'chat/a.pdf'", nil); err != nil {
				t.Fatal(err)
			}
		}, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, ctx, id, c, reads := quietLibrary(t)
			if r := runPass(t, s, ctx, id); r.Documents != 0 || *reads != 1 {
				t.Fatalf("the library is not quiet: %+v after %d due reads", r, *reads)
			}
			tc.change(t, c)
			if r := runPass(t, s, ctx, id); r.Documents != tc.want || *reads != 2 {
				t.Fatalf("after the change: %+v after %d due reads, want %d documents from a second read", r, *reads, tc.want)
			}
		})
	}
}

// lateOlderReindex quiets a library of two documents at the clock's time, then stamps the older one
// again with a time between the two: neither the count nor the maximum moves.
func lateOlderReindex(t *testing.T, s *Store, ctx context.Context, id string, c *arcadedb.Client) {
	t.Helper()
	indexDocument(t, c, "chat/first.pdf", "2026-12-18 06:37:41.618", "una nota")
	indexDocument(t, c, "chat/late.pdf", "2026-12-18 06:37:41.615", "un'altra nota")
	runPass(t, s, ctx, id)
	runPass(t, s, ctx, id)
	if _, err := c.Command(ctx, "UPDATE IndexedDocument SET indexed_at = '2026-12-18 06:37:41.616' WHERE source_key = 'chat/late.pdf'", nil); err != nil {
		t.Fatal(err)
	}
}

func TestPassReadsALateOlderReindexAfterTheSafetyInterval(t *testing.T) {
	s, ctx, id, c := indexedLibrary(t)
	start := time.Date(2026, 12, 18, 10, 0, 0, 0, time.UTC)
	now := fixClock(s, start)
	reads := countDueReads(t)
	lateOlderReindex(t, s, ctx, id, c)
	before := *reads
	*now = start.Add(time.Minute)
	if r := runPass(t, s, ctx, id); r.Documents != 0 || *reads != before {
		t.Fatalf("a minute later: %+v after %d due reads, want none", r, *reads-before)
	}
	*now = start.Add(dueReadEvery + time.Second)
	if r := runPass(t, s, ctx, id); r.Documents != 1 || *reads != before+1 {
		t.Fatalf("after the safety interval: %+v after %d due reads, want the late document from one read", r, *reads-before)
	}
}

// A clock stepped back (NTP, a resumed VM) must not make the last record look fresh for longer.
func TestPassDoesNotTrustARecordFromTheFuture(t *testing.T) {
	s, ctx, id, c := indexedLibrary(t)
	start := time.Date(2026, 12, 18, 10, 0, 0, 0, time.UTC)
	now := fixClock(s, start)
	reads := countDueReads(t)
	lateOlderReindex(t, s, ctx, id, c)
	before := *reads
	*now = start.Add(-time.Hour)
	if r := runPass(t, s, ctx, id); r.Documents != 1 || *reads != before+1 {
		t.Fatalf("with the clock an hour back: %+v after %d due reads, want the late document from one read", r, *reads-before)
	}
}

func TestPassFallsBackToTheDueReadWhenTheSignatureFails(t *testing.T) {
	s, ctx, id, c := indexedLibrary(t)
	indexDocument(t, c, "chat/a.pdf", "2026-12-18 10:00:00.000", "una nota")
	saved := readLibrarySignature
	t.Cleanup(func() { readLibrarySignature = saved })
	readLibrarySignature = func(context.Context, *arcadedb.Client) (librarySignature, error) {
		return librarySignature{}, errors.New("signature down")
	}
	reads := countDueReads(t)
	read := 0
	for range 2 {
		r, err := s.RunPass(ctx, id)
		if err == nil || !strings.Contains(err.Error(), "signature down") {
			t.Fatalf("err = %v, want the signature's failure", err)
		}
		read += r.Documents
	}
	if *reads != 2 || read != 1 {
		t.Fatalf("%d due reads gave %d documents, want one read per pass and the document once", *reads, read)
	}
}

// What fails while a pass writes can quote a name of the paper: the error says the fault without it.
func TestAPassErrorQuotesNothing(t *testing.T) {
	s, ctx, id, c := indexedLibrary(t)
	indexDocument(t, c, "chat/a.pdf", paperAt, "una nota")
	savedDue, savedSignature := readDocumentsDue, readLibrarySignature
	t.Cleanup(func() { readDocumentsDue, readLibrarySignature = savedDue, savedSignature })
	fault := func(status int) error {
		return fmt.Errorf("chat/a.pdf: %w", &arcadedb.ServerError{Status: status, Kind: "duplicate", Detail: valdorsa})
	}
	readDocumentsDue = func(context.Context, *arcadedb.Client, int) ([]DocumentText, error) { return nil, fault(503) }
	readLibrarySignature = func(context.Context, *arcadedb.Client) (librarySignature, error) {
		return librarySignature{}, fault(500)
	}
	_, err := s.RunPass(ctx, id)
	if err == nil || err.Error() != "arcadedb: http 503: duplicate\narcadedb: http 500: duplicate" {
		t.Fatalf("err = %v", err)
	}
}

func TestPassSignatureHasItsIndexedAtIndex(t *testing.T) {
	s, ctx, id, c := indexedLibrary(t)
	if _, err := s.Record(ctx, id, "chat/a.pdf"); err != nil {
		t.Fatal(err)
	}
	rows, err := c.Query(ctx, "SELECT name FROM schema:indexes WHERE name = 'IndexedDocument[indexed_at]'", nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 1 {
		t.Fatalf("indexes named IndexedDocument[indexed_at]: %v, want one", rows)
	}
}
