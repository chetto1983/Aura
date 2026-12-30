// Package docfields is the store of the fields an operator keeps on their documents: type,
// counterparty, date, tags and custom fields, each value with who set it, plus the operator's
// lists and the history (docs/superpowers/specs/2026-10-18-document-fields-design.md, decision 2
// as amended after Task 0).
//
// Everything lives in the identity's own ArcadeDB database, reached through the tenant
// resolver: another identity's records are not forbidden here, they are in another database and
// read as not found. ArcadeDB triggers copy the filterable projection onto the passages the
// search scans, so this package never writes CocoIndex's rows.
package docfields

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/chetto1983/aura/internal/arcadedb"
)

var (
	// ErrNotFound is a record or label this identity cannot see, whether it does not exist or
	// belongs to someone else: the database per identity makes the two indistinguishable.
	ErrNotFound = errors.New("not found in this identity's document fields")
	// ErrInvalid wraps every validation refusal; its message names what to fix.
	ErrInvalid = errors.New("invalid document fields input")
	// ErrNameTaken is the ErrInvalid of a name already on its list: the page has a sentence for it.
	ErrNameTaken = errors.New("a name already on the list")
)

// Store reads and writes one identity's document fields at a time.
type Store struct {
	tenants   arcadedb.TenantClientResolver
	now       func() time.Time
	searches  *searchMemory
	own       OwnNames
	delivered Delivered

	mu      sync.Mutex
	ensured map[string]schemaState
	quietAt map[string]quietRecord
	// beforeMarked holds the identities whose papers from before are marked (fill_marks.go).
	beforeMarked map[string]bool
	// beforeSorted holds those whose papers from before are told apart from what is no paper (fill_waiting.go).
	beforeSorted map[string]bool
}

// schemaState is how far an identity's database has been prepared: schemaComplete once the
// library's mark names the current triggers, so every row reads what is stored.
type schemaState int

const (
	schemaUnseen schemaState = iota
	schemaTypes
	schemaReady
	schemaComplete
)

// New builds a Store over the tenant resolver. It performs no I/O.
func New(tenants arcadedb.TenantClientResolver) *Store {
	return &Store{tenants: tenants, now: func() time.Time { return time.Now().UTC() },
		searches: newSearchMemory(searchMemoryTTL, searchMemoryMaxKeys), ensured: map[string]schemaState{},
		quietAt: map[string]quietRecord{}, beforeMarked: map[string]bool{}, beforeSorted: map[string]bool{}}
}

// OwnNames gives a test of a name: whether it is the person's own, or a firm of theirs. A paper made out
// to them names it too, and it is not the other party.
type OwnNames func(ctx context.Context, identityID string) (own func(name string) bool, err error)

// WithOwnNames gives s the own names, which RunPass asks for each time it has papers to read. Without
// them it takes every name for the other party's.
func (s *Store) WithOwnNames(read OwnNames) *Store {
	s.own = read
	return s
}

// client resolves the identity's database and prepares it: the types once, then the triggers,
// which cannot exist before the identity's first ingest, so until then each call checks again,
// at the cost of one schema read. Preparation is serialized per identity: two DDL passes over one
// database at once fail inside ArcadeDB.
func (s *Store) client(ctx context.Context, identityID string) (*arcadedb.Client, error) {
	c, err := s.tenants.For(ctx, identityID)
	if err != nil {
		return nil, fmt.Errorf("document fields for %s: %w", identityID, err)
	}
	if s.state(identityID) >= schemaReady {
		return c, nil
	}
	defer lockIdentity(identityID)()
	state := s.state(identityID)
	from := state
	if state == schemaUnseen {
		if err := c.EnsureDocumentFieldsTypes(ctx); err != nil {
			return nil, err
		}
		state = schemaTypes
	}
	if state == schemaTypes {
		ready, err := c.EnsureDocumentFieldsTriggers(ctx)
		if err != nil {
			return nil, err
		}
		if ready {
			state = schemaReady
		}
	}
	s.advance(identityID, from, state)
	return c, nil
}

func (s *Store) state(identityID string) schemaState {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.ensured[identityID]
}

// advance moves the identity's state from one step to a later one, and leaves a state another
// caller has already moved alone.
func (s *Store) advance(identityID string, from, to schemaState) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.ensured[identityID] == from {
		s.ensured[identityID] = to
	}
}

// identityWrites serializes the writes to one identity's records within this process, the only
// writer: change and carry read a record, alter it and write it back whole, so an operator's edit
// and the pass's suggestion on the same document must not interleave. Package level, because the
// file manager, the search and the pass each build their own Store.
//
// Each lock is a channel of one slot, not a sync.Mutex, because it hands over in order: a release
// passes the slot to the oldest waiter. The completion locks again right after each batch, and a
// sync.Mutex let it win over an edit woken by the release, so the edit waited for a second batch
// (measured 2026-12-13: 200-230 ms against batches of 110-140 ms). The hand-over is the runtime's
// behaviour for a receive on a full channel with a queued sender, pinned by
// TestLockIdentityHandsOverToTheWaiter; a release called twice blocks for good, where a
// sync.Mutex panicked, so every caller releases once.
var identityWrites sync.Map

func lockIdentity(identityID string) func() {
	held, _ := identityWrites.LoadOrStore(identityID, make(chan struct{}, 1))
	slot := held.(chan struct{})
	slot <- struct{}{}
	return func() { <-slot }
}

func invalid(format string, a ...any) error {
	return fmt.Errorf("%w: %s", ErrInvalid, fmt.Sprintf(format, a...))
}
