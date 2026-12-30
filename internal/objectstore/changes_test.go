package objectstore

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

const changesIdentity = "5b1c1f9e-2d43-4b8a-9a43-6f1d2c3b4a5e"

type recordedChange struct {
	identityID string
	ref        ObjectRef
	eventName  string
}

type fakeChangeLog struct {
	mu      sync.Mutex
	changes []recordedChange
	err     error
}

func (l *fakeChangeLog) Record(_ context.Context, identityID string, ref ObjectRef, eventName string) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.changes = append(l.changes, recordedChange{identityID: identityID, ref: ref, eventName: eventName})
	return l.err
}

func (l *fakeChangeLog) recorded() []recordedChange {
	l.mu.Lock()
	defer l.mu.Unlock()
	return slices.Clone(l.changes)
}

func TestRecordChangesRecordsSucceededWrites(t *testing.T) {
	ctx := context.Background()
	log := &fakeChangeLog{}
	store := RecordChanges(NewFake(), changesIdentity, log)
	one := ObjectRef{Bucket: "bucket-a", Key: "x/one file è.txt"}
	two := ObjectRef{Bucket: "bucket-a", Key: "x/two.txt"}

	if _, err := store.Put(ctx, one, strings.NewReader("hello"), PutOptions{MIMEType: "text/plain"}); err != nil {
		t.Fatalf("Put: %v", err)
	}
	if err := store.Copy(ctx, one, two, CopyOptions{}); err != nil {
		t.Fatalf("Copy: %v", err)
	}
	if err := store.Delete(ctx, one); err != nil {
		t.Fatalf("Delete: %v", err)
	}
	afterWrites := len(log.recorded())

	if _, err := store.Head(ctx, two); err != nil {
		t.Fatalf("Head: %v", err)
	}
	body, _, err := store.Get(ctx, two)
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	_ = body.Close()
	from, err := store.GetFrom(ctx, two, 1)
	if err != nil {
		t.Fatalf("GetFrom: %v", err)
	}
	_ = from.Close()
	if _, err := store.List(ctx, ListRequest{Bucket: "bucket-a"}); err != nil {
		t.Fatalf("List: %v", err)
	}
	if _, err := store.PresignPut(ctx, PresignPutRequest{Ref: ObjectRef{Bucket: "bucket-a", Key: "x/three.txt"}}); err != nil {
		t.Fatalf("PresignPut: %v", err)
	}

	want := []recordedChange{
		{identityID: changesIdentity, ref: one, eventName: EventPut},
		{identityID: changesIdentity, ref: two, eventName: EventCopy},
		{identityID: changesIdentity, ref: one, eventName: EventDelete},
	}
	if got := log.recorded(); !slices.Equal(got, want) {
		t.Fatalf("recorded = %+v, want %+v", got, want)
	}
	if afterWrites != len(want) {
		t.Fatalf("recorded %d changes after the writes, want %d", afterWrites, len(want))
	}
}

// A picture Aura drew is nothing for the ingest to read: a row for one would wake a run at every
// first look at a document.
func TestRecordChangesSkipsTheDocumentPictures(t *testing.T) {
	log := &fakeChangeLog{}
	fake := NewFake()
	store := RecordChanges(fake, changesIdentity, log)
	picture := ObjectRef{Bucket: "bucket-a", Key: DocumentPreviewKey("aa")}
	if picture.Key != ".aura-previews/v1/aa.png" {
		t.Fatalf("picture key = %q", picture.Key)
	}
	if _, err := store.Put(t.Context(), picture, strings.NewReader("png"), PutOptions{}); err != nil {
		t.Fatal(err)
	}
	if _, err := fake.Head(t.Context(), picture); err != nil {
		t.Fatalf("the picture was not written: %v", err)
	}
	if err := store.Delete(t.Context(), picture); err != nil {
		t.Fatal(err)
	}
	if got := log.recorded(); len(got) != 0 {
		t.Fatalf("recorded = %+v, want nothing for a picture", got)
	}
	theirs := ObjectRef{Bucket: "bucket-a", Key: "x/.aura-previews/a.png"}
	if _, err := store.Put(t.Context(), theirs, strings.NewReader("png"), PutOptions{}); err != nil {
		t.Fatal(err)
	}
	if got := log.recorded(); len(got) != 1 {
		t.Fatalf("recorded = %+v, want the person's own file", got)
	}
}

func TestRecordChangesSkipsAFailedWrite(t *testing.T) {
	log := &fakeChangeLog{}
	store := RecordChanges(NewFake(), changesIdentity, log)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	ref := ObjectRef{Bucket: "bucket-a", Key: "x/one.txt"}

	if _, err := store.Put(ctx, ref, strings.NewReader("hello"), PutOptions{}); err == nil {
		t.Fatal("Put on a cancelled context succeeded, want the store's refusal")
	}
	if err := store.Copy(context.Background(), ref, ObjectRef{Bucket: "bucket-a", Key: "x/two.txt"}, CopyOptions{}); err == nil {
		t.Fatal("Copy of a missing source succeeded, want the store's refusal")
	}
	if err := store.Delete(ctx, ref); err == nil {
		t.Fatal("Delete on a cancelled context succeeded, want the store's refusal")
	}
	if got := log.recorded(); len(got) != 0 {
		t.Fatalf("recorded = %+v, want nothing for failed writes", got)
	}
}

func TestRecordChangesKeepsAWriteWhenTheLogFails(t *testing.T) {
	ctx := context.Background()
	inner := NewFake()
	log := &fakeChangeLog{err: errors.New("postgres down")}
	store := RecordChanges(inner, changesIdentity, log)
	ref := ObjectRef{Bucket: "bucket-a", Key: "x/one.txt"}

	attrs, err := store.Put(ctx, ref, strings.NewReader("hello"), PutOptions{MIMEType: "text/plain"})
	if err != nil {
		t.Fatalf("Put = %v, want nil when only the log fails", err)
	}
	stored, err := inner.Head(ctx, ref)
	if err != nil {
		t.Fatalf("Head on the inner store: %v", err)
	}
	if attrs.ETag != stored.ETag || attrs.SizeBytes != 5 {
		t.Fatalf("Put attrs = %+v, want the store's %+v", attrs, stored)
	}
	if len(log.recorded()) != 1 {
		t.Fatalf("log calls = %d, want 1", len(log.recorded()))
	}
}

func TestRecordChangesLeavesANonUUIDIdentityUnwrapped(t *testing.T) {
	inner := NewFake()
	log := &fakeChangeLog{}
	for _, identityID := range []string{"", "local", "not-a-uuid"} {
		if got := RecordChanges(inner, identityID, log); got != Store(inner) {
			t.Fatalf("RecordChanges(%q) wrapped the store, want it unwrapped", identityID)
		}
	}
	if got := RecordChanges(inner, changesIdentity, nil); got != Store(inner) {
		t.Fatal("RecordChanges with a nil log wrapped the store, want it unwrapped")
	}
}

// A request cancelled right after its write must not lose the row: the write is done.
func TestRecordChangeSurvivesACancelledContext(t *testing.T) {
	log := &ctxCheckingLog{}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	RecordChange(ctx, log, changesIdentity, ObjectRef{Bucket: "bucket-a", Key: "x/one.txt"}, EventPut)

	if log.calls != 1 || log.ctxErr != nil {
		t.Fatalf("Record calls = %d, ctx err = %v, want 1 call with a live context", log.calls, log.ctxErr)
	}
}

// Detached from the request, the row still needs a bound of its own: a stuck Postgres must not
// hold the write's caller.
func TestRecordChangeBoundsTheRecordInTime(t *testing.T) {
	log := &ctxCheckingLog{}

	RecordChange(context.Background(), log, changesIdentity, ObjectRef{Bucket: "bucket-a", Key: "x/one.txt"}, EventPut)

	if !log.hasDeadline || log.untilDeadline > recordTimeout {
		t.Fatalf("Record deadline set = %v, %v away, want one within %v", log.hasDeadline, log.untilDeadline, recordTimeout)
	}
}

type ctxCheckingLog struct {
	calls         int
	ctxErr        error
	hasDeadline   bool
	untilDeadline time.Duration
}

func (l *ctxCheckingLog) Record(ctx context.Context, _ string, _ ObjectRef, _ string) error {
	l.calls++
	l.ctxErr = ctx.Err()
	var deadline time.Time
	deadline, l.hasDeadline = ctx.Deadline()
	l.untilDeadline = time.Until(deadline)
	return nil
}

func TestRecordChangeWarningNeverNamesTheFile(t *testing.T) {
	var logged bytes.Buffer
	previous := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&logged, nil)))
	t.Cleanup(func() { slog.SetDefault(previous) })

	RecordChange(context.Background(), &fakeChangeLog{err: errors.New("postgres down")}, changesIdentity,
		ObjectRef{Bucket: "bucket-a", Key: "x/secret-plan.txt"}, EventPut)

	out := logged.String()
	if !strings.Contains(out, "postgres down") || !strings.Contains(out, "bucket-a") || !strings.Contains(out, changesIdentity) {
		t.Fatalf("log = %q, want the identity, bucket and cause", out)
	}
	if strings.Contains(out, "secret-plan") {
		t.Fatalf("log = %q, carries the file name", out)
	}
}
