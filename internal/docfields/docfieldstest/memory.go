package docfieldstest

import (
	"cmp"
	"context"
	"fmt"
	"path"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/chetto1983/aura/internal/docfields"
)

// Memory keeps document records by key, each with its trash mark, as docfields.Store does: a mark
// lives on the record, and a move carries both. RunTrashContract holds it to the real store.
// Record ids are r1, r2, … in the order records are made, so a test can name trash keys.
type Memory struct {
	mu      sync.Mutex
	records map[string]map[string]*record // identity → key → record
	nextID  int
}

type record struct {
	id   string
	mark *docfields.TrashedDocument
}

// NewMemory is an empty store.
func NewMemory() *Memory {
	return &Memory{records: map[string]map[string]*record{}}
}

func (m *Memory) keys(identityID string) map[string]*record {
	if m.records[identityID] == nil {
		m.records[identityID] = map[string]*record{}
	}
	return m.records[identityID]
}

func (m *Memory) newRecord() *record {
	m.nextID++
	return &record{id: fmt.Sprintf("r%d", m.nextID)}
}

// Move carries fromKey's record, with its mark, onto toKey.
func (m *Memory) Move(_ context.Context, identityID, fromKey, toKey string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.carry(identityID, fromKey, toKey, false)
	return nil
}

// CopyRecord gives toKey a new record of its own.
func (m *Memory) CopyRecord(_ context.Context, identityID, fromKey, toKey string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.carry(identityID, fromKey, toKey, true)
	return nil
}

// Remove drops key's record, if it has one.
func (m *Memory) Remove(_ context.Context, identityID, key string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.carry(identityID, "", key, false)
	return nil
}

// carry replaces the record on toKey by fromKey's, moved or copied, as docfields' carry does; a
// copy is a new record and carries no trash mark.
func (m *Memory) carry(identityID, fromKey, toKey string, copied bool) {
	if fromKey == toKey {
		return
	}
	keys := m.keys(identityID)
	delete(keys, toKey)
	source, found := keys[fromKey]
	switch {
	case fromKey == "" || !found:
	case copied:
		keys[toKey] = m.newRecord()
	default:
		keys[toKey] = source
		delete(keys, fromKey)
	}
}

// MarkTrashed marks key's record, made if it has none, as going to the trash.
func (m *Memory) MarkTrashed(_ context.Context, identityID, key, name string, now, purgeAfter time.Time) (docfields.TrashedDocument, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if name == "" {
		name = path.Base(key)
	}
	keys := m.keys(identityID)
	r, found := keys[key]
	if !found {
		r = m.newRecord()
		keys[key] = r
	}
	r.mark = &docfields.TrashedDocument{RecordID: r.id, FileName: name, OriginalKey: key,
		TrashKey: docfields.TrashPrefix + r.id + "/" + key, TrashedAt: now, PurgeAfter: purgeAfter}
	return *r.mark, nil
}

// ClearTrashed takes a record's mark back.
func (m *Memory) ClearTrashed(_ context.Context, identityID, recordID string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, r := range m.keys(identityID) {
		if r.id == recordID {
			r.mark = nil
		}
	}
	return nil
}

// Trashed is a marked record under the trash prefix, or docfields.ErrNotFound.
func (m *Memory) Trashed(_ context.Context, identityID, recordID string) (docfields.TrashedDocument, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, t := range m.trash(identityID) {
		if t.RecordID == recordID {
			return t, nil
		}
	}
	return docfields.TrashedDocument{}, fmt.Errorf("%w: %s is not in the trash", docfields.ErrNotFound, recordID)
}

// TrashList is the trash, most recently deleted first.
func (m *Memory) TrashList(_ context.Context, identityID string) ([]docfields.TrashedDocument, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.trash(identityID), nil
}

// ExpiredTrash is the trash whose purge time has come.
func (m *Memory) ExpiredTrash(_ context.Context, identityID string, now time.Time) ([]docfields.TrashedDocument, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return slices.DeleteFunc(m.trash(identityID), func(t docfields.TrashedDocument) bool {
		return t.PurgeAfter.IsZero() || t.PurgeAfter.After(now)
	}), nil
}

// trash is what docfields lists: marked records under the trash prefix, newest first.
func (m *Memory) trash(identityID string) []docfields.TrashedDocument {
	out := []docfields.TrashedDocument{}
	for key, r := range m.keys(identityID) {
		if r.mark != nil && strings.HasPrefix(key, docfields.TrashPrefix) {
			t := *r.mark
			t.TrashKey = key
			out = append(out, t)
		}
	}
	slices.SortFunc(out, func(a, b docfields.TrashedDocument) int {
		return cmp.Or(b.TrashedAt.Compare(a.TrashedAt), strings.Compare(a.RecordID, b.RecordID))
	})
	return out
}
