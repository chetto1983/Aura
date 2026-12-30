package objectstore

import (
	"context"
	"io"
	"log/slog"
	"strings"
	"time"

	"github.com/google/uuid"
)

// recordTimeout bounds one row's insert, which runs detached from its request.
const recordTimeout = 5 * time.Second

// The event names of RustFS's bucket notifications, so a switch to RustFS changes only who
// writes the rows the ingest follows.
const (
	EventPut    = "s3:ObjectCreated:Put"
	EventCopy   = "s3:ObjectCreated:Copy"
	EventDelete = "s3:ObjectRemoved:Delete"
)

// ChangeLog records one write to an identity's bucket, so the ingest follows the changes
// instead of re-listing the bucket.
type ChangeLog interface {
	Record(ctx context.Context, identityID string, ref ObjectRef, eventName string) error
}

// RecordChanges returns store with every successful Put, Copy and Delete recorded in log for
// identityID. With no log, or an identityID that is not a UUID (no identity row can own it),
// it returns store itself. Whether the store's bucket is one an ingest follows is the caller's
// to say: the shared bucket has no ingest, so the caller does not wrap it.
func RecordChanges(store Store, identityID string, log ChangeLog) Store {
	id, ok := recordableIdentity(identityID, log)
	if !ok {
		return store
	}
	return &recordingStore{Store: store, identityID: id, log: log}
}

// RecordChange records one write the caller has already made. It never fails the write: a
// lost row only delays the file to the ingest's next full pass, which lists the bucket. The
// write is already done, so a cancelled ctx must not lose its row. The record is synchronous:
// a slow Postgres delays each write's caller by up to recordTimeout.
//
// A document's picture is left out: the ingest skips it, and any row wakes a run.
func RecordChange(ctx context.Context, log ChangeLog, identityID string, ref ObjectRef, eventName string) {
	if strings.HasPrefix(ref.Key, PreviewsPrefix) {
		return
	}
	id, ok := recordableIdentity(identityID, log)
	if !ok {
		return
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), recordTimeout)
	defer cancel()
	if err := log.Record(ctx, id, ref, eventName); err != nil {
		slog.Warn("object change not recorded",
			"identity_id", id, "bucket", ref.Bucket, "event", eventName, "err", err)
	}
}

func recordableIdentity(identityID string, log ChangeLog) (string, bool) {
	if log == nil {
		return "", false
	}
	id, err := uuid.Parse(identityID)
	if err != nil {
		return "", false
	}
	return id.String(), true
}

type recordingStore struct {
	Store
	identityID string
	log        ChangeLog
}

func (s *recordingStore) Put(ctx context.Context, ref ObjectRef, body io.Reader, opts PutOptions) (Attrs, error) {
	attrs, err := s.Store.Put(ctx, ref, body, opts)
	if err == nil {
		RecordChange(ctx, s.log, s.identityID, ref, EventPut)
	}
	return attrs, err
}

func (s *recordingStore) Copy(ctx context.Context, src, dst ObjectRef, opts CopyOptions) error {
	err := s.Store.Copy(ctx, src, dst, opts)
	if err == nil {
		RecordChange(ctx, s.log, s.identityID, dst, EventCopy)
	}
	return err
}

func (s *recordingStore) Delete(ctx context.Context, ref ObjectRef) error {
	err := s.Store.Delete(ctx, ref)
	if err == nil {
		RecordChange(ctx, s.log, s.identityID, ref, EventDelete)
	}
	return err
}
