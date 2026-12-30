//go:build db_integration

package crmserver_test

import (
	"context"
	"errors"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/chetto1983/aura/internal/crm"
	"github.com/chetto1983/aura/internal/crm/crmtest"
	"github.com/chetto1983/aura/internal/objectstore"
)

const day = 24 * time.Hour

// deleting is a bucket that counts the objects taken away, and does before first: it may refuse, or wait.
type deleting struct {
	*objectstore.FakeStore
	before func(ctx context.Context, key string) error
	mu     sync.Mutex
	taken  map[string]int
}

func newDeleting() *deleting {
	return &deleting{FakeStore: objectstore.NewFake(), taken: map[string]int{}}
}

func (d *deleting) Delete(ctx context.Context, ref objectstore.ObjectRef) error {
	if d.before != nil {
		if err := d.before(ctx, ref.Key); err != nil {
			return err
		}
	}
	d.mu.Lock()
	d.taken[ref.Key]++
	d.mu.Unlock()
	return d.FakeStore.Delete(ctx, ref)
}

// aged makes the row of a file that old, in the UTC the service writes.
func (f filing) aged(id string, age time.Duration) {
	f.t.Helper()
	f.run("UPDATE media SET created_at = $2::timestamp WHERE uuid = $1", id, time.Now().UTC().Add(-age).Format("2006-01-02 15:04:05"))
}

func (f filing) has(id string) bool {
	f.t.Helper()
	return f.one("SELECT count(*)::text FROM media WHERE uuid = $1", id) == "1"
}

func (f filing) object(id string) string {
	f.t.Helper()
	return "uploads/" + id + "/" + f.one("SELECT file_name FROM media WHERE uuid = $1", id)
}

func (f filing) isKept(key string) bool {
	f.t.Helper()
	_, is := f.held()[key]
	return is
}

func (f filing) clean() (int, error) {
	f.t.Helper()
	return f.store.CleanPendingFiles(f.t.Context(), f.files, day)
}

// attach writes a note that links the file, and answers the note's id.
func (f filing) attach(file crm.StoredFile) string {
	f.t.Helper()
	return f.made("create-note-tool", noteWith(f.t, file.Markdown))
}

// oldPendingRow is a pending file as an old installation left it, with its object in the bucket.
func (f filing) oldPendingRow(properties string) (id, key string) {
	f.t.Helper()
	id = uuid.NewString()
	key = "uploads/" + id + "/01MAWK000000000000000000AC.pdf"
	f.run(`INSERT INTO media (model_type, model_id, uuid, collection_name, name, file_name, mime_type, disk, conversions_disk, size,
		   manipulations, custom_properties, generated_conversions, responsive_images, order_column, created_at, updated_at, workspace_id)
		 SELECT 'workspace', w.id, $1, 'pending-uploads', 'vecchio.pdf', '01MAWK000000000000000000AC.pdf', 'application/pdf', 's3', 's3', 3,
		   '[]', $2::json, '[]', '[]', 1, '2020-01-01 10:00:00', '2020-01-01 10:00:00', w.id FROM workspaces w`, id, properties)
	if _, err := f.bucket.Put(f.t.Context(), objectstore.ObjectRef{Bucket: crmtest.Bucket, Key: key},
		strings.NewReader("abc"), objectstore.PutOptions{Size: 3, MIMEType: "application/pdf"}); err != nil {
		f.t.Fatal(err)
	}
	return id, key
}

func TestCleaning(t *testing.T) {
	t.Parallel()
	bucket := newDeleting()
	f := newFiling(t, bucket)
	old := f.upload("vecchio.pdf", sampleOf(t, "pdf"))
	recent := f.upload("di ieri.pdf", sampleOf(t, "pdf"))
	linked := f.upload("in una nota.pdf", sampleOf(t, "pdf"))
	ofDeleted := f.upload("di una nota cancellata.pdf", sampleOf(t, "pdf"))
	f.attach(linked)
	gone := f.attach(ofDeleted)
	f.ok("delete-note-tool", `{"id":"`+gone+`"}`)
	released := f.upload("tolto.pdf", sampleOf(t, "pdf"))
	note := f.attach(released)
	f.ok("update-note-tool", bodyOf(t, note, "Senza più il file."))
	f.aged(recent.ID, day-time.Hour)
	for _, id := range []string{old.ID, linked.ID, ofDeleted.ID} {
		f.aged(id, day+time.Hour)
	}
	f.aged(released.ID, day-time.Hour)
	announced := f.announce("mai arrivato.pdf")
	never := strings.TrimSuffix(announced.UploadID, ".pdf")
	f.aged(never, day+time.Hour)
	theirs := map[string]string{}
	for _, properties := range []string{"[]", "{}", "null", `{"released_by":"note 01"}`} {
		id, key := f.oldPendingRow(properties)
		theirs[id] = key
	}
	oldKey := f.object(old.ID)

	removed, err := f.clean()
	if err != nil || removed != 6 {
		t.Fatalf("removed %d, %v; want 6", removed, err)
	}
	for _, id := range []string{old.ID, never} {
		if f.has(id) {
			t.Errorf("the row of a file pending for 25 hours is still there")
		}
	}
	if f.isKept(oldKey) {
		t.Errorf("its object is still in the bucket")
	}
	for id, key := range theirs {
		if f.has(id) || f.isKept(key) {
			t.Errorf("a file an old installation left pending stays: row %t, object %t", f.has(id), f.isKept(key))
		}
	}
	for what, id := range map[string]string{"pending for 23 hours": recent.ID, "linked": linked.ID, "of a deleted note": ofDeleted.ID, "released 23 hours ago": released.ID} {
		if !f.has(id) || !f.isKept(f.object(id)) {
			t.Errorf("the file %s is gone", what)
		}
	}
	// The row announced and never sent has no object to take away.
	if len(bucket.taken) != 5 {
		t.Errorf("objects taken away: %v", bucket.taken)
	}
	f.aged(released.ID, day+time.Hour)
	if removed, err = f.clean(); err != nil || removed != 1 || f.has(released.ID) {
		t.Errorf("a file released 25 hours ago: removed %d, %v", removed, err)
	}
}

func TestCleaningBucketDown(t *testing.T) {
	t.Parallel()
	bucket := newDeleting()
	f := newFiling(t, bucket)
	first, second := f.upload("uno.pdf", sampleOf(t, "pdf")), f.upload("due.pdf", sampleOf(t, "pdf"))
	f.aged(first.ID, 2*day)
	f.aged(second.ID, 2*day)
	var asked int
	bucket.before = func(context.Context, string) error { asked++; return errors.New("connection refused") }

	removed, err := f.clean()
	if err == nil || removed != 0 || !f.has(first.ID) || !f.has(second.ID) {
		t.Fatalf("removed %d, %v; rows %t %t", removed, err, f.has(first.ID), f.has(second.ID))
	}
	// The hourly line says which file the bucket refuses.
	if !strings.Contains(err.Error(), first.ID) {
		t.Errorf("the error does not name the file: %v", err)
	}
	// A silent bucket is waited for once, not once for each file.
	if asked != 1 {
		t.Errorf("the bucket was asked %d times", asked)
	}
	bucket.before = nil
	if removed, err = f.clean(); err != nil || removed != 2 || f.has(first.ID) || f.has(second.ID) {
		t.Errorf("the next hour: removed %d, %v", removed, err)
	}
}

// A save that wants a row the cleaning holds waits for one delete, however slow the bucket, and no more.
func TestCleaningHoldsOneRowAtATime(t *testing.T) {
	t.Parallel()
	bucket := newDeleting()
	f := newFiling(t, bucket)
	for range 3 {
		f.aged(f.upload("uno.pdf", sampleOf(t, "pdf")).ID, 2*day)
	}
	var held []string
	bucket.before = func(context.Context, string) error {
		// The rows that another cannot lock: all of them, less those it can.
		held = append(held, f.one(`SELECT (count(*) - (SELECT count(*) FROM (SELECT 1 FROM media FOR UPDATE SKIP LOCKED) free))::text FROM media`))
		return nil
	}
	if removed, err := f.clean(); err != nil || removed != 3 || !slices.Equal(held, []string{"1", "1", "1"}) {
		t.Errorf("removed %d, %v; rows held at each delete: %v", removed, err, held)
	}
}

// A stop between two files leaves the first gone, row and object, and the second whole.
func TestCleaningStopped(t *testing.T) {
	t.Parallel()
	bucket := newDeleting()
	f := newFiling(t, bucket)
	first, second := f.upload("uno.pdf", sampleOf(t, "pdf")), f.upload("due.pdf", sampleOf(t, "pdf"))
	f.aged(first.ID, 2*day)
	f.aged(second.ID, 2*day)
	keys := []string{f.object(first.ID), f.object(second.ID)}
	ctx, stop := context.WithCancel(t.Context())
	defer stop()
	bucket.before = func(ctx context.Context, key string) error {
		if key == keys[1] {
			stop()
			return ctx.Err()
		}
		return nil
	}

	removed, err := f.store.CleanPendingFiles(ctx, f.files, day)
	if err == nil || removed != 1 {
		t.Fatalf("removed %d, %v; want one and the stop", removed, err)
	}
	if f.has(first.ID) || f.isKept(keys[0]) || !f.has(second.ID) || !f.isKept(keys[1]) {
		t.Errorf("first: row %t, object %t; second: row %t, object %t",
			f.has(first.ID), f.isKept(keys[0]), f.has(second.ID), f.isKept(keys[1]))
	}
}

func TestTwoCleanings(t *testing.T) {
	f := newFiling(t, newDeleting())
	bucket := f.bucket.(*deleting)
	const many = 25
	var keys []string
	for range many {
		file := f.upload("uno.pdf", sampleOf(t, "pdf"))
		f.aged(file.ID, 2*day)
		keys = append(keys, f.object(file.ID))
	}
	bucket.before = func(context.Context, string) error { time.Sleep(time.Millisecond); return nil }
	other := crm.New(f.pool, crm.Options{Files: f.files})
	var group sync.WaitGroup
	removed, failed := [2]int{}, [2]error{}
	for i, store := range []*crm.Store{f.store, other} {
		group.Go(func() { removed[i], failed[i] = store.CleanPendingFiles(t.Context(), f.files, day) })
	}
	group.Wait()
	if failed[0] != nil || failed[1] != nil || removed[0]+removed[1] != many {
		t.Fatalf("removed %v, %v", removed, failed)
	}
	var taken []string
	for key, times := range bucket.taken {
		if times != 1 {
			t.Errorf("%s was taken away %d times", key, times)
		}
		taken = append(taken, key)
	}
	slices.Sort(taken)
	slices.Sort(keys)
	if !slices.Equal(taken, keys) || len(f.held()) != 0 {
		t.Errorf("taken away %d of %d, %d left", len(taken), many, len(f.held()))
	}
}

// A note saved at the moment of the cleaning keeps its file: the cleaning passes by a row that a save holds.
func TestCleaningPassesByAFileBeingSaved(t *testing.T) {
	t.Parallel()
	f := newFiling(t, newDeleting())
	file := f.upload("uno.pdf", sampleOf(t, "pdf"))
	f.aged(file.ID, 2*day)
	saving, err := f.pool.Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = saving.Rollback(context.Background()) }()
	// What a save does: the lock of moves, then the claim of moveFiles.
	for _, sql := range []string{
		"SELECT 1 FROM media WHERE uuid = $1 FOR NO KEY UPDATE",
		"UPDATE media SET collection_name = 'attachments' WHERE uuid = $1",
	} {
		if _, err := saving.Exec(t.Context(), sql, file.ID); err != nil {
			t.Fatal(err)
		}
	}
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	if removed, err := f.store.CleanPendingFiles(ctx, f.files, day); err != nil || removed != 0 {
		t.Fatalf("while the note is saved: removed %d, %v", removed, err)
	}
	if err := saving.Commit(t.Context()); err != nil {
		t.Fatal(err)
	}
	if removed, err := f.clean(); err != nil || removed != 0 || !f.has(file.ID) || !f.isKept(f.object(file.ID)) {
		t.Errorf("once saved: removed %d, %v", removed, err)
	}
}

// A save that comes while the cleaning is taking its file waits, and finds it gone: the note is saved with a
// link that opens nothing, as any link to a file that is not there.
func TestAFileBeingCleanedIsNotClaimed(t *testing.T) {
	bucket := newDeleting()
	f := newFiling(t, bucket)
	file := f.upload("uno.pdf", sampleOf(t, "pdf"))
	f.aged(file.ID, 2*day)
	key := f.object(file.ID)
	reached, release := make(chan struct{}), make(chan struct{})
	bucket.before = func(context.Context, string) error {
		close(reached)
		<-release
		return nil
	}
	cleaned := make(chan error, 1)
	go func() {
		removed, err := f.store.CleanPendingFiles(t.Context(), f.files, day)
		if err == nil && removed != 1 {
			err = errors.New("nothing was removed")
		}
		cleaned <- err
	}()
	select {
	case <-reached:
	case err := <-cleaned:
		t.Fatalf("the cleaning never reached the bucket: %v", err)
	}
	answered := make(chan answer, 1)
	go func() {
		got, err := f.ask(question{Person: f.person, Role: "admin", Call: "create-note-tool", Arguments: []byte(noteWith(t, file.Markdown))})
		if err != nil {
			t.Error(err)
		}
		answered <- got
	}()
	waitsForALock(t, f)
	close(release)
	if err := <-cleaned; err != nil {
		t.Fatal(err)
	}
	got := <-answered
	if got.IsError || f.has(file.ID) || f.isKept(key) {
		t.Fatalf("refused %t (%v), row %t, object %t", got.IsError, got.Value, f.has(file.ID), f.isKept(key))
	}
}

// waitsForALock returns when some statement on the test's database waits for another's lock.
func waitsForALock(t *testing.T, f filing) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for f.one("SELECT count(*)::text FROM pg_stat_activity WHERE datname = current_database() AND wait_event_type = 'Lock'") == "0" {
		if time.Now().After(deadline) {
			t.Fatal("the save never waited for the row the cleaning holds")
		}
		time.Sleep(10 * time.Millisecond)
	}
}
