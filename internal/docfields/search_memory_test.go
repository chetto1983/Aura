package docfields

import (
	"context"
	"errors"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"go.uber.org/goleak"
)

var memoryStart = time.Date(2026, 12, 14, 10, 0, 0, 0, time.UTC)

var libraryV1 = libraryVersion{passages: 3, latest: "2026-12-14 10:00:00.000"}

// countingRead is a read that answers keys and counts how often it ran.
func countingRead(keys ...string) (func(context.Context) (contentHits, error), *atomic.Int64) {
	var reads atomic.Int64
	return func(context.Context) (contentHits, error) {
		reads.Add(1)
		return hitsOf(keys...), nil
	}, &reads
}

func hitsOf(keys ...string) contentHits {
	hits := contentHits{keys: keys, best: map[string]string{}}
	for i, key := range keys {
		hits.best[key] = "#1:" + string(rune('0'+i))
	}
	return hits
}

func mustHits(t *testing.T, m *searchMemory, identity, phrase string, now time.Time, read func(context.Context) (contentHits, error)) contentHits {
	t.Helper()
	hits, err := m.hits(context.Background(), identity, phrase, libraryV1, now, read)
	if err != nil {
		t.Fatal(err)
	}
	return hits
}

func TestSearchMemoryKeepsAReadingForItsTTL(t *testing.T) {
	m := newSearchMemory(searchMemoryTTL, searchMemoryMaxKeys)
	read, reads := countingRead("a", "b")
	mustHits(t, m, "id-1", `"valve"`, memoryStart, read)
	got := mustHits(t, m, "id-1", `"valve"`, memoryStart.Add(5*time.Minute-time.Second), read)
	if reads.Load() != 1 || !slices.Equal(got.keys, []string{"a", "b"}) || got.best["b"] != "#1:1" {
		t.Fatalf("within the ttl: %d reads, %+v", reads.Load(), got)
	}
	mustHits(t, m, "id-1", `"valve"`, memoryStart.Add(5*time.Minute+time.Second), read)
	if reads.Load() != 2 {
		t.Fatalf("after the ttl: %d reads, want 2", reads.Load())
	}
}

// TestSearchMemoryRereadsWhenTheLibraryChanges: a reading is kept for the library it was taken
// from, so a document indexed meanwhile, which changes the version, is found at once.
func TestSearchMemoryRereadsWhenTheLibraryChanges(t *testing.T) {
	m := newSearchMemory(searchMemoryTTL, searchMemoryMaxKeys)
	read, reads := countingRead("a")
	at := func(version libraryVersion) {
		t.Helper()
		if _, err := m.hits(context.Background(), "id-1", `"valve"`, version, memoryStart, read); err != nil {
			t.Fatal(err)
		}
	}
	at(libraryV1)
	at(libraryV1)
	if reads.Load() != 1 {
		t.Fatalf("same library: %d reads, want 1", reads.Load())
	}
	at(libraryVersion{passages: 4, latest: libraryV1.latest})
	at(libraryVersion{passages: 4, latest: "2026-12-14 10:05:00.000"})
	if reads.Load() != 3 {
		t.Fatalf("after two changes: %d reads, want 3", reads.Load())
	}
	at(libraryVersion{passages: 4, latest: "2026-12-14 10:05:00.000"})
	if reads.Load() != 3 || m.weight != 2 {
		t.Fatalf("the changed library again: %d reads and weight %d, want 3 and one reading kept", reads.Load(), m.weight)
	}
}

func TestSearchMemoryIsPerIdentity(t *testing.T) {
	m := newSearchMemory(searchMemoryTTL, searchMemoryMaxKeys)
	readOne, readsOne := countingRead("one.txt")
	readTwo, readsTwo := countingRead("two.txt")
	mustHits(t, m, "id-1", `"valve"`, memoryStart, readOne)
	got := mustHits(t, m, "id-2", `"valve"`, memoryStart, readTwo)
	if readsOne.Load() != 1 || readsTwo.Load() != 1 || !slices.Equal(got.keys, []string{"two.txt"}) {
		t.Fatalf("id-2 got %v after %d and %d reads", got.keys, readsOne.Load(), readsTwo.Load())
	}
	if got := mustHits(t, m, "id-1", `"valve"`, memoryStart, readTwo); !slices.Equal(got.keys, []string{"one.txt"}) {
		t.Fatalf("id-1 got %v", got.keys)
	}
}

func TestSearchMemoryKeepsPhrasesApart(t *testing.T) {
	m := newSearchMemory(searchMemoryTTL, searchMemoryMaxKeys)
	read, reads := countingRead("a")
	for _, phrase := range []string{lucenePhrase(`5" pipe`), lucenePhrase(`5\ pipe`), lucenePhrase(`5 pipe`), lucenePhrase(`5 pipè`)} {
		mustHits(t, m, "id-1", phrase, memoryStart, read)
	}
	if reads.Load() != 4 {
		t.Fatalf("%d reads for four phrases", reads.Load())
	}
}

func TestSearchMemoryReadsOnceForConcurrentCallers(t *testing.T) {
	defer goleak.VerifyNone(t, goleak.IgnoreCurrent())
	m := newSearchMemory(searchMemoryTTL, searchMemoryMaxKeys)
	release := make(chan struct{})
	var reads atomic.Int64
	read := func(context.Context) (contentHits, error) {
		reads.Add(1)
		<-release
		return hitsOf("a", "b"), nil
	}
	var wg sync.WaitGroup
	got := make([]contentHits, 20)
	errs := make([]error, 20)
	for i := range 20 {
		wg.Go(func() {
			got[i], errs[i] = m.hits(context.Background(), "id-1", `"valve"`, libraryV1, memoryStart, read)
		})
	}
	for reads.Load() == 0 {
		time.Sleep(time.Millisecond)
	}
	time.Sleep(20 * time.Millisecond)
	close(release)
	wg.Wait()
	if reads.Load() != 1 {
		t.Fatalf("%d reads for 20 callers", reads.Load())
	}
	for i := range got {
		if errs[i] != nil || !slices.Equal(got[i].keys, []string{"a", "b"}) {
			t.Fatalf("caller %d: %v %v", i, got[i].keys, errs[i])
		}
	}
}

func TestSearchMemorySurvivesACancelledCaller(t *testing.T) {
	defer goleak.VerifyNone(t, goleak.IgnoreCurrent())
	m := newSearchMemory(searchMemoryTTL, searchMemoryMaxKeys)
	started, release := make(chan struct{}), make(chan struct{})
	var reads atomic.Int64
	read := func(ctx context.Context) (contentHits, error) {
		reads.Add(1)
		close(started)
		<-release
		if ctx.Err() != nil {
			return contentHits{}, ctx.Err()
		}
		return hitsOf("a"), nil
	}
	ctx, cancel := context.WithCancel(context.Background())
	first := make(chan error, 1)
	go func() {
		_, err := m.hits(ctx, "id-1", `"valve"`, libraryV1, memoryStart, read)
		first <- err
	}()
	<-started
	cancel()
	if err := <-first; !errors.Is(err, context.Canceled) {
		t.Fatalf("the cancelled caller got %v", err)
	}
	type answer struct {
		hits contentHits
		err  error
	}
	second := make(chan answer, 1)
	go func() {
		hits, err := m.hits(context.Background(), "id-1", `"valve"`, libraryV1, memoryStart, read)
		second <- answer{hits, err}
	}()
	time.Sleep(20 * time.Millisecond)
	close(release)
	if got := <-second; got.err != nil || !slices.Equal(got.hits.keys, []string{"a"}) {
		t.Fatalf("the second caller got %v %v", got.hits.keys, got.err)
	}
	if got := mustHits(t, m, "id-1", `"valve"`, memoryStart, read); !slices.Equal(got.keys, []string{"a"}) || reads.Load() != 1 {
		t.Fatalf("the third caller got %v after %d reads", got.keys, reads.Load())
	}
}

func TestSearchMemoryForgetsAFailedReading(t *testing.T) {
	m := newSearchMemory(searchMemoryTTL, searchMemoryMaxKeys)
	fault := errors.New("arcadedb: http 500")
	var reads atomic.Int64
	read := func(context.Context) (contentHits, error) {
		if reads.Add(1) == 1 {
			return contentHits{}, fault
		}
		return hitsOf("a"), nil
	}
	if _, err := m.hits(context.Background(), "id-1", `"valve"`, libraryV1, memoryStart, read); !errors.Is(err, fault) {
		t.Fatalf("got %v, want the fault", err)
	}
	if got := mustHits(t, m, "id-1", `"valve"`, memoryStart, read); !slices.Equal(got.keys, []string{"a"}) || reads.Load() != 2 {
		t.Fatalf("got %v after %d reads", got.keys, reads.Load())
	}
}

func TestSearchMemoryDropsTheOldestOverItsKeys(t *testing.T) {
	m := newSearchMemory(searchMemoryTTL, 10)
	four := func(prefix string) []string { return []string{prefix + "1", prefix + "2", prefix + "3", prefix + "4"} }
	reads := map[string]*atomic.Int64{}
	for _, phrase := range []string{`"a"`, `"b"`, `"c"`} {
		read, n := countingRead(four(phrase)...)
		reads[phrase] = n
		mustHits(t, m, "id-1", phrase, memoryStart, read)
	}
	// The newest first: reading "a" again keeps it, which drops "b".
	for _, phrase := range []string{`"c"`, `"b"`, `"a"`} {
		read, _ := countingRead(four(phrase)...)
		mustHits(t, m, "id-1", phrase, memoryStart, func(ctx context.Context) (contentHits, error) {
			reads[phrase].Add(1)
			return read(ctx)
		})
	}
	if reads[`"a"`].Load() != 2 || reads[`"b"`].Load() != 1 || reads[`"c"`].Load() != 1 {
		t.Fatalf("reads a=%d b=%d c=%d, want the oldest alone read again", reads[`"a"`].Load(), reads[`"b"`].Load(), reads[`"c"`].Load())
	}
	eleven := make([]string, 11)
	for i := range eleven {
		eleven[i] = string(rune('k' + i))
	}
	big, bigReads := countingRead(eleven...)
	if got := mustHits(t, m, "id-1", `"big"`, memoryStart, big); len(got.keys) != 11 {
		t.Fatalf("the reading over the bound returned %d keys", len(got.keys))
	}
	mustHits(t, m, "id-1", `"big"`, memoryStart, big)
	if bigReads.Load() != 2 {
		t.Fatalf("a reading over the bound was kept: %d reads", bigReads.Load())
	}
}

func TestSearchMemoryCountsAnEmptyReading(t *testing.T) {
	m := newSearchMemory(searchMemoryTTL, 3)
	read, reads := countingRead()
	for _, phrase := range []string{`"a"`, `"b"`, `"c"`, `"d"`, `"a"`} {
		mustHits(t, m, "id-1", phrase, memoryStart, read)
	}
	if reads.Load() != 5 {
		t.Fatalf("%d reads: four empty readings fit a bound of 3", reads.Load())
	}
}

func TestSearchMemoryExpiresWhenTheClockStepsBack(t *testing.T) {
	m := newSearchMemory(searchMemoryTTL, searchMemoryMaxKeys)
	read, reads := countingRead("a")
	mustHits(t, m, "id-1", `"valve"`, memoryStart, read)
	mustHits(t, m, "id-1", `"valve"`, memoryStart.Add(-time.Second), read)
	if reads.Load() != 2 {
		t.Fatalf("%d reads: a reading from the future was reused", reads.Load())
	}
}

func TestSearchMemoryReadsALongPhraseEveryTime(t *testing.T) {
	m := newSearchMemory(searchMemoryTTL, searchMemoryMaxKeys)
	for _, tc := range []struct {
		size, reads int64
	}{{searchMemoryMaxPhrase, 1}, {searchMemoryMaxPhrase + 1, 2}} {
		phrase := `"` + strings.Repeat("v", int(tc.size)-2) + `"`
		read, reads := countingRead()
		mustHits(t, m, "id-1", phrase, memoryStart, read)
		mustHits(t, m, "id-1", phrase, memoryStart.Add(time.Second), read)
		if reads.Load() != tc.reads {
			t.Errorf("a phrase of %d bytes read %d times, want %d", tc.size, reads.Load(), tc.reads)
		}
	}
}
