package assets

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/chetto1983/aura/internal/identityctx"
	"github.com/chetto1983/aura/internal/objectstore"
	"github.com/jackc/pgx/v5"
)

const (
	unitSharedBucket = "aura-assets"
	unitOwnerA       = "11111111-1111-1111-1111-111111111111"
	unitOwnerBucketA = "aura-11111111-1111-1111-1111-111111111111"
)

// fakeResolver returns fixed creds/err regardless of ctx — the recording StoreFactory below
// proves resolveObjects routed to it (or short-circuited to shared) as expected.
type fakeResolver struct {
	creds objectstore.Credentials
	err   error
}

func (f fakeResolver) Resolve(context.Context) (objectstore.Credentials, error) {
	return f.creds, f.err
}

type recordingFactory struct {
	calls []objectstore.Credentials
	store objectstore.Store
	err   error
}

func (r *recordingFactory) factory(creds objectstore.Credentials) (objectstore.Store, error) {
	r.calls = append(r.calls, creds)
	return r.store, r.err
}

func TestResolveObjectsFallbackDiscipline(t *testing.T) {
	shared := objectstore.NewFake()
	perID := objectstore.NewFake()

	t.Run("nil resolver/factory -> shared", func(t *testing.T) {
		rf := &recordingFactory{store: perID}
		got, bucket, err := resolveObjects(context.Background(), nil, rf.factory, shared, unitSharedBucket, nil)
		if err != nil || got != shared || bucket != unitSharedBucket {
			t.Fatalf("nil resolver = (%v,%q,%v), want shared", got != shared, bucket, err)
		}
		got, bucket, err = resolveObjects(context.Background(), fakeResolver{creds: objectstore.Credentials{Bucket: unitOwnerBucketA}}, nil, shared, unitSharedBucket, nil)
		if err != nil || got != shared || bucket != unitSharedBucket {
			t.Fatalf("nil factory = (%v,%q,%v), want shared", got != shared, bucket, err)
		}
		if len(rf.calls) != 0 {
			t.Fatalf("factory called %d times on the nil-seam path, want 0", len(rf.calls))
		}
	})

	// REWRITTEN, and the old assertion is the reason. It required ErrNoRows to resolve to
	// the SHARED bucket, which reads as a harmless degradation and is not one: measured on
	// the live deployment, 26 identities had zero rows in aura.identity_object_store, so
	// every one of them resolved to the same bucket with the same credential and the file
	// manager showed each of them everyone else's files. The layer below already forbade
	// this in as many words -- "must resolve to nothing (fail closed), never to the shared
	// or another identity's bucket (F-007)" -- so the test was pinning a defect against its
	// own design.
	t.Run("unprovisioned -> fail closed, never the shared bucket", func(t *testing.T) {
		rf := &recordingFactory{store: perID}
		res := fakeResolver{err: fmt.Errorf("objectstore identity: resolve: %w", pgx.ErrNoRows)}
		got, bucket, err := resolveObjects(context.Background(), res, rf.factory, shared, unitSharedBucket, nil)
		if err == nil {
			t.Fatalf("unprovisioned resolved to (%q) instead of failing closed", bucket)
		}
		if got != nil || bucket != "" {
			t.Fatalf("unprovisioned handed back a store/bucket: (%v,%q)", got != nil, bucket)
		}
		if !errors.Is(err, pgx.ErrNoRows) {
			t.Fatalf("err = %v, want the underlying ErrNoRows so callers can still tell why", err)
		}
		if len(rf.calls) != 0 {
			t.Fatalf("factory called %d times while failing closed, want 0", len(rf.calls))
		}
	})

	t.Run("local/shared principal (creds.Bucket==shared) -> shared, no rebuild", func(t *testing.T) {
		rf := &recordingFactory{store: perID}
		res := fakeResolver{creds: objectstore.Credentials{Bucket: unitSharedBucket, AccessKey: "SHARED"}}
		got, bucket, err := resolveObjects(context.Background(), res, rf.factory, shared, unitSharedBucket, nil)
		if err != nil || got != shared || bucket != unitSharedBucket {
			t.Fatalf("local = (%v,%q,%v), want shared", got != shared, bucket, err)
		}
		if len(rf.calls) != 0 {
			t.Fatalf("factory rebuilt a store for the local principal, want 0 (reuse shared)")
		}
	})

	t.Run("per-identity -> factory store + owner bucket", func(t *testing.T) {
		rf := &recordingFactory{store: perID}
		res := fakeResolver{creds: objectstore.Credentials{Bucket: unitOwnerBucketA, AccessKey: "AKA", SecretKey: "SKA"}}
		got, bucket, err := resolveObjects(context.Background(), res, rf.factory, shared, unitSharedBucket, nil)
		if err != nil {
			t.Fatalf("per-identity resolve err = %v", err)
		}
		if got != perID || bucket != unitOwnerBucketA {
			t.Fatalf("per-identity = (perID=%v,%q), want (perID,%q)", got == perID, bucket, unitOwnerBucketA)
		}
		if len(rf.calls) != 1 || rf.calls[0].AccessKey != "AKA" {
			t.Fatalf("factory calls = %#v, want one call with owner creds", rf.calls)
		}
	})

	t.Run("real resolve error propagates", func(t *testing.T) {
		rf := &recordingFactory{store: perID}
		boom := errors.New("decrypt failed")
		_, _, err := resolveObjects(context.Background(), fakeResolver{err: boom}, rf.factory, shared, unitSharedBucket, nil)
		if !errors.Is(err, boom) {
			t.Fatalf("resolve error = %v, want propagated %v", err, boom)
		}
	})

	t.Run("factory error propagates", func(t *testing.T) {
		boom := errors.New("s3 build failed")
		rf := &recordingFactory{err: boom}
		res := fakeResolver{creds: objectstore.Credentials{Bucket: unitOwnerBucketA, AccessKey: "AKA"}}
		if _, _, err := resolveObjects(context.Background(), res, rf.factory, shared, unitSharedBucket, nil); !errors.Is(err, boom) {
			t.Fatalf("factory error = %v, want propagated %v", err, boom)
		}
	})
}

func TestObjectResolverBundleStoreForAsset(t *testing.T) {
	shared := objectstore.NewFake()
	perID := objectstore.NewFake()
	ownerAsset := Asset{IdentityID: unitOwnerA, ObjectBucket: unitOwnerBucketA}

	t.Run("nil bundle -> shared", func(t *testing.T) {
		var b *ObjectResolverBundle
		got, err := b.storeForAsset(context.Background(), shared, ownerAsset)
		if err != nil || got != shared {
			t.Fatalf("nil bundle = (%v,%v), want shared", got == shared, err)
		}
	})

	t.Run("per-identity owner -> owner store (owner creds, NOT shared)", func(t *testing.T) {
		rf := &recordingFactory{store: perID}
		b := &ObjectResolverBundle{
			Resolver:         fakeResolver{creds: objectstore.Credentials{Bucket: unitOwnerBucketA, AccessKey: "AKA"}},
			PerIdentityStore: rf.factory,
			SharedBucket:     unitSharedBucket,
		}
		got, err := b.storeForAsset(context.Background(), shared, ownerAsset)
		if err != nil || got != perID {
			t.Fatalf("owner store = (perID=%v,%v), want perID", got == perID, err)
		}
		if len(rf.calls) != 1 || rf.calls[0].AccessKey != "AKA" {
			t.Fatalf("factory calls = %#v, want owner creds (F-007: never the shared global key)", rf.calls)
		}
	})

	// Same correction on the background-worker path: a processor for an unprovisioned owner
	// must NOT quietly read and write the shared bucket on that owner's behalf.
	t.Run("unprovisioned owner -> fail closed, not the shared store", func(t *testing.T) {
		rf := &recordingFactory{store: perID}
		b := &ObjectResolverBundle{
			Resolver:         fakeResolver{err: fmt.Errorf("resolve: %w", pgx.ErrNoRows)},
			PerIdentityStore: rf.factory,
			SharedBucket:     unitSharedBucket,
		}
		got, err := b.storeForAsset(context.Background(), shared, ownerAsset)
		if err == nil || got != nil {
			t.Fatalf("unprovisioned owner = (store=%v,%v), want a refusal", got != nil, err)
		}
	})
}

// TestServiceIngestRoutesBytesToPerIdentityBucket proves the WRITE path: with a resolver
// returning A's creds, IngestTelegramFile lands A's bytes in A's store/bucket — NOT the shared
// store. A nil resolver keeps the shared-path behavior (existing tests already cover it).
func TestServiceIngestRoutesBytesToPerIdentityBucket(t *testing.T) {
	store := newFakeAssetStore()
	shared := objectstore.NewFake()
	perID := objectstore.NewFake()
	rf := &recordingFactory{store: perID}
	svc := &Service{
		Store:            store,
		Objects:          shared,
		IdentityObjects:  fakeResolver{creds: objectstore.Credentials{Bucket: unitOwnerBucketA, AccessKey: "AKA", SecretKey: "SKA"}},
		PerIdentityStore: rf.factory,
		Limits:           Limits{MaxDocumentBytes: 100, MaxImageBytes: 100, MaxAudioBytes: 100},
		Bucket:           unitSharedBucket,
	}

	asset, err := svc.IngestTelegramFile(context.Background(), TelegramIngestRequest{
		IdentityID: unitOwnerA,
		ChatID:     1,
		FileID:     "f1",
		FileName:   "voice.ogg",
		MIMEType:   "audio/ogg",
		Modality:   ModalityAudio,
		SizeBytes:  int64(len("OggS bytes")),
		Reader:     strings.NewReader("OggS bytes"),
	})
	if err != nil {
		t.Fatalf("IngestTelegramFile: %v", err)
	}
	if asset.ObjectBucket != unitOwnerBucketA {
		t.Fatalf("asset.ObjectBucket = %q, want owner bucket %q", asset.ObjectBucket, unitOwnerBucketA)
	}
	ref := objectstore.ObjectRef{Bucket: asset.ObjectBucket, Key: asset.ObjectKey}
	if _, err := perID.Head(context.Background(), ref); err != nil {
		t.Fatalf("owner object missing from per-identity store: %v", err)
	}
	if _, err := shared.Head(context.Background(), ref); err == nil {
		t.Fatal("owner bytes leaked into the SHARED store, want them ONLY in the per-identity store")
	}
	if len(rf.calls) == 0 || rf.calls[0].AccessKey != "AKA" {
		t.Fatalf("factory calls = %#v, want the per-identity write to build A's store", rf.calls)
	}
}

// TestServicePresignNilResolverKeepsSharedBucket pins the backward-compatible shared path:
// with no resolver every op targets the shared bucket (the operator/local principal).
func TestServicePresignNilResolverKeepsSharedBucket(t *testing.T) {
	store := newFakeAssetStore()
	svc := &Service{
		Store:   store,
		Objects: objectstore.NewFake(),
		Limits:  Limits{MaxDocumentBytes: 100, MaxImageBytes: 100, MaxAudioBytes: 100},
		Bucket:  unitSharedBucket,
	}
	resp, err := svc.Presign(context.Background(), PresignRequest{
		IdentityID:        unitOwnerA,
		SourceKind:        SourceWeb,
		ThreadID:          "t1",
		FileName:          "note.txt",
		MIMEType:          "text/plain",
		DeclaredSizeBytes: 4,
		ModalityHint:      ModalityDocument,
	})
	if err != nil {
		t.Fatalf("Presign: %v", err)
	}
	if resp.Asset.ObjectBucket != unitSharedBucket {
		t.Fatalf("nil-resolver Presign bucket = %q, want shared %q", resp.Asset.ObjectBucket, unitSharedBucket)
	}
}

type recordedChange struct {
	identityID string
	ref        objectstore.ObjectRef
	eventName  string
}

type recordingChangeLog struct {
	mu      sync.Mutex
	changes []recordedChange
}

func (l *recordingChangeLog) Record(_ context.Context, identityID string, ref objectstore.ObjectRef, eventName string) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.changes = append(l.changes, recordedChange{identityID: identityID, ref: ref, eventName: eventName})
	return nil
}

func (l *recordingChangeLog) recorded() []recordedChange {
	l.mu.Lock()
	defer l.mu.Unlock()
	return slices.Clone(l.changes)
}

// The agent ingest resolves its store under a stamped context and writes with the caller's,
// which may carry no identity: the row must name the identity the store was resolved for.
func TestResolveObjectsRecordsTheResolvedIdentity(t *testing.T) {
	ownerCreds := objectstore.Credentials{Bucket: unitOwnerBucketA, AccessKey: "AKA"}
	ownerCtx := identityctx.WithIdentityID(context.Background(), unitOwnerA)
	for name, resolve := range map[string]func(objectstore.ChangeLog) (objectstore.Store, error){
		"per-identity bucket": func(log objectstore.ChangeLog) (objectstore.Store, error) {
			st, _, err := resolveObjects(ownerCtx, fakeResolver{creds: ownerCreds},
				(&recordingFactory{store: objectstore.NewFake()}).factory, objectstore.NewFake(), unitSharedBucket, log)
			return st, err
		},
		"background owner": func(log objectstore.ChangeLog) (objectstore.Store, error) {
			b := &ObjectResolverBundle{
				Resolver:         fakeResolver{creds: ownerCreds},
				PerIdentityStore: (&recordingFactory{store: objectstore.NewFake()}).factory,
				SharedBucket:     unitSharedBucket,
				Changes:          log,
			}
			st, _, err := b.ResolveForIdentity(context.Background(), objectstore.NewFake(), unitOwnerA)
			return st, err
		},
	} {
		t.Run(name, func(t *testing.T) {
			log := &recordingChangeLog{}
			st, err := resolve(log)
			if err != nil {
				t.Fatalf("resolve: %v", err)
			}
			ref := objectstore.ObjectRef{Bucket: unitOwnerBucketA, Key: "Documenti/nota.txt"}
			if _, err := st.Put(context.Background(), ref, strings.NewReader("nota"), objectstore.PutOptions{}); err != nil {
				t.Fatalf("Put: %v", err)
			}
			want := []recordedChange{{identityID: unitOwnerA, ref: ref, eventName: objectstore.EventPut}}
			if got := log.recorded(); !slices.Equal(got, want) {
				t.Fatalf("recorded = %+v, want %+v", got, want)
			}
		})
	}
}

// The shared bucket has no ingest, so its rows would never be pruned: only identity buckets record.
func TestResolveObjectsDoesNotRecordTheSharedBucket(t *testing.T) {
	ownerCtx := identityctx.WithIdentityID(context.Background(), unitOwnerA)
	ref := objectstore.ObjectRef{Bucket: unitSharedBucket, Key: "Documenti/nota.txt"}
	for name, resolve := range map[string]func(objectstore.ChangeLog) (objectstore.Store, error){
		"resolver returns the shared bucket": func(log objectstore.ChangeLog) (objectstore.Store, error) {
			st, _, err := resolveObjects(ownerCtx, fakeResolver{creds: objectstore.Credentials{Bucket: unitSharedBucket}},
				(&recordingFactory{}).factory, objectstore.NewFake(), unitSharedBucket, log)
			return st, err
		},
		"no resolver": func(log objectstore.ChangeLog) (objectstore.Store, error) {
			st, _, err := resolveObjects(ownerCtx, nil, nil, objectstore.NewFake(), unitSharedBucket, log)
			return st, err
		},
	} {
		t.Run(name, func(t *testing.T) {
			log := &recordingChangeLog{}
			st, err := resolve(log)
			if err != nil {
				t.Fatalf("resolve: %v", err)
			}
			if _, err := st.Put(context.Background(), ref, strings.NewReader("nota"), objectstore.PutOptions{}); err != nil {
				t.Fatalf("Put: %v", err)
			}
			if got := log.recorded(); len(got) != 0 {
				t.Fatalf("recorded = %+v, want nothing for the shared bucket", got)
			}
		})
	}
}
