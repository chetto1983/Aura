package docfields

import (
	"context"
	"fmt"
	"slices"
	"sync"
	"time"

	"golang.org/x/sync/singleflight"
)

const (
	// searchMemoryTTL is how long a content search's documents are reused: a page turn, the
	// neighbours and the counts of one search stop paying the 1-8 s of reading it (measured
	// 2026-12-14 on 100,000 documents). A document ingested meanwhile changes the library's
	// version, which ends the reading at once.
	searchMemoryTTL = 5 * time.Minute
	// searchMemoryMaxKeys bounds the memory across every identity, each reading weighing its keys
	// plus one, so a search that found nothing counts too: 70,550 keys took about 12 MB.
	searchMemoryMaxKeys = 200_000
	// searchMemoryMaxPhrase bounds the phrase a reading is kept under: the request allows 16 KB,
	// so 200,000 readings that found nothing could otherwise hold 3.2 GB of phrases.
	searchMemoryMaxPhrase = 256
)

type searchKey struct{ identityID, phrase string }

// libraryVersion is what the ingest changes in an identity's library: its passage count, and the
// latest time a document was indexed. A document added, removed or indexed again moves it.
type libraryVersion struct {
	passages int64
	latest   string
}

type searchEntry struct {
	hits    contentHits
	version libraryVersion
	at      time.Time
}

// searchMemory keeps each identity's content search readings for its ttl, swept when it is
// touched (as internal/skills/loader.go does), so it runs no goroutine of its own.
type searchMemory struct {
	ttl     time.Duration
	maxKeys int

	mu      sync.Mutex
	entries map[searchKey]searchEntry
	order   []searchKey // oldest first
	weight  int         // the weight of every entry kept
	reads   singleflight.Group
}

func newSearchMemory(ttl time.Duration, maxKeys int) *searchMemory {
	return &searchMemory{ttl: ttl, maxKeys: maxKeys, entries: map[searchKey]searchEntry{}}
}

// hits returns the reading of phrase for identityID, from memory while it is younger than the
// ttl and was taken from the same version of the library, otherwise from read, which runs once
// for concurrent callers. The reading does not stop
// when its caller gives up, so the request that replaced an abandoned one gets its answer; the
// client's own timeout still bounds it. A failed reading is not kept.
func (m *searchMemory) hits(ctx context.Context, identityID, phrase string, version libraryVersion, now time.Time,
	read func(context.Context) (contentHits, error)) (contentHits, error) {
	key := searchKey{identityID, phrase}
	if hits, ok := m.recall(key, version, now); ok {
		return hits, nil
	}
	// Neither the identity, a UUID, nor the version holds a NUL, so the phrase after them is
	// told apart even when it does.
	flight := fmt.Sprintf("%s\x00%d\x00%s\x00%s", identityID, version.passages, version.latest, phrase)
	done := m.reads.DoChan(flight, func() (any, error) {
		// A flight that ended between the recall above and this one has kept its reading.
		if hits, ok := m.recall(key, version, now); ok {
			return hits, nil
		}
		hits, err := read(context.WithoutCancel(ctx))
		if err == nil {
			m.keep(key, hits, version, now)
		}
		return hits, err
	})
	select {
	case <-ctx.Done():
		return contentHits{}, ctx.Err()
	case answer := <-done:
		if answer.Err != nil {
			return contentHits{}, answer.Err
		}
		return answer.Val.(contentHits), nil
	}
}

func (m *searchMemory) recall(key searchKey, version libraryVersion, now time.Time) (contentHits, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.sweep(now)
	entry, ok := m.entries[key]
	if !ok || entry.version != version || m.expired(entry, now) {
		return contentHits{}, false
	}
	return entry.hits, true
}

// expired is a reading no longer younger than the ttl, or one from the future: the store's clock
// is the wall clock, which can step back. The entries are swept from the oldest kept, so one kept
// later with an earlier clock is checked on its own too.
func (m *searchMemory) expired(entry searchEntry, now time.Time) bool {
	age := now.Sub(entry.at)
	return age < 0 || age >= m.ttl
}

func weight(hits contentHits) int { return 1 + len(hits.keys) }

// keep remembers a reading in place of the phrase's earlier one, dropping the oldest ones until
// the bound holds. A reading larger than the bound, or under a phrase longer than
// searchMemoryMaxPhrase, is not kept.
func (m *searchMemory) keep(key searchKey, hits contentHits, version libraryVersion, now time.Time) {
	if len(key.phrase) > searchMemoryMaxPhrase {
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.forget(key)
	if weight(hits) > m.maxKeys {
		return
	}
	for m.weight+weight(hits) > m.maxKeys {
		m.forget(m.order[0])
	}
	m.entries[key] = searchEntry{hits: hits, version: version, at: now}
	m.order = append(m.order, key)
	m.weight += weight(hits)
}

// sweep forgets the readings older than the ttl. Caller holds m.mu.
func (m *searchMemory) sweep(now time.Time) {
	for len(m.order) > 0 && m.expired(m.entries[m.order[0]], now) {
		m.forget(m.order[0])
	}
}

// forget drops one reading, if it is kept. Caller holds m.mu.
func (m *searchMemory) forget(key searchKey) {
	entry, ok := m.entries[key]
	if !ok {
		return
	}
	delete(m.entries, key)
	if m.order[0] == key {
		m.order = m.order[1:] // the sweep and the bound always drop the oldest
	} else {
		m.order = slices.DeleteFunc(m.order, func(k searchKey) bool { return k == key })
	}
	m.weight -= weight(entry.hits)
}
