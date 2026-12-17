package assets

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/chetto1983/aura/internal/objectstore"
)

func TestServiceFinalizeRefusesOversizedActualObject(t *testing.T) {
	svc, _ := newAssetServiceTestRig(t, Limits{
		MaxDocumentBytes: 5,
		MaxImageBytes:    100,
		MaxAudioBytes:    100,
	})

	resp, err := svc.Presign(context.Background(), PresignRequest{
		IdentityID:        serviceIdentityID,
		SourceKind:        SourceWeb,
		ThreadID:          "thread-1",
		FileName:          "manual.pdf",
		MIMEType:          "application/pdf",
		DeclaredSizeBytes: 4,
	})
	if err != nil {
		t.Fatalf("Presign() error = %v", err)
	}
	ref := objectstore.ObjectRef{Bucket: resp.Asset.ObjectBucket, Key: resp.Asset.ObjectKey}
	if _, err := svc.Objects.Put(context.Background(), ref, strings.NewReader("123456"), objectstore.PutOptions{MIMEType: "application/pdf", Size: 6}); err != nil {
		t.Fatalf("Put object: %v", err)
	}

	updated, err := svc.Finalize(context.Background(), serviceIdentityID, resp.Asset.ID)
	if err == nil {
		t.Fatal("Finalize() succeeded, want oversized refusal")
	}
	if updated.Status != StatusRefused || updated.ErrorCode != "asset_refused" {
		t.Fatalf("Finalize() updated asset = %#v, want refused asset", updated)
	}
	if _, err := svc.Objects.Head(context.Background(), ref); err == nil {
		t.Fatal("oversized object still exists after refusal")
	}
}

// A presigned PUT that never carried its body leaves a 0-byte object the browser believes it
// uploaded. Finalize used to accept it: the Studio picker then drew a broken tile, and the chat
// card offered an asset with nothing behind it (live, 2026-09-19).
func TestServiceFinalizeRefusesAnObjectShorterThanDeclared(t *testing.T) {
	for _, tc := range []struct {
		name     string
		declared int64
		stored   string
	}{
		{name: "empty object", declared: 4, stored: ""},
		{name: "truncated object", declared: 6, stored: "123"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			svc, _ := newAssetServiceTestRig(t, Limits{MaxDocumentBytes: 100, MaxImageBytes: 100, MaxAudioBytes: 100})

			resp, err := svc.Presign(context.Background(), PresignRequest{
				IdentityID:        serviceIdentityID,
				SourceKind:        SourceWeb,
				ThreadID:          "thread-1",
				FileName:          "manual.pdf",
				MIMEType:          "application/pdf",
				DeclaredSizeBytes: tc.declared,
			})
			if err != nil {
				t.Fatalf("Presign() error = %v", err)
			}
			ref := objectstore.ObjectRef{Bucket: resp.Asset.ObjectBucket, Key: resp.Asset.ObjectKey}
			if _, err := svc.Objects.Put(context.Background(), ref, strings.NewReader(tc.stored), objectstore.PutOptions{
				MIMEType: "application/pdf",
				Size:     int64(len(tc.stored)),
			}); err != nil {
				t.Fatalf("Put object: %v", err)
			}

			updated, err := svc.Finalize(context.Background(), serviceIdentityID, resp.Asset.ID)
			if err == nil {
				t.Fatal("Finalize() succeeded, want a short-object refusal")
			}
			if updated.Status != StatusRefused || updated.ErrorCode != "asset_refused" {
				t.Fatalf("Finalize() updated asset = %#v, want refused asset", updated)
			}
			if _, err := svc.Objects.Head(context.Background(), ref); err == nil {
				t.Fatal("short object still exists after refusal")
			}
		})
	}
}

// Pictures and clips land in their own folder. The bucket is the identity's own and the file
// manager shows it, so a person browsing it used to find one bag of ids: their PDF, their
// screenshot and a generated clip all under `chat/`.
func TestServicePresignPutsMediaInItsOwnFolder(t *testing.T) {
	for _, tc := range []struct {
		name     string
		fileName string
		mimeType string
		want     string
	}{
		{name: "a clip", fileName: "clip.mp4", mimeType: "video/mp4", want: "media/"},
		{name: "a picture", fileName: "panel.png", mimeType: "image/png", want: "media/"},
		{name: "a sound", fileName: "bed.wav", mimeType: "audio/wav", want: "media/"},
		{name: "a document", fileName: "manual.pdf", mimeType: "application/pdf", want: "chat/"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			svc, _ := newAssetServiceTestRig(t, Limits{
				MaxDocumentBytes: 100, MaxImageBytes: 100, MaxAudioBytes: 100, MaxVideoBytes: 100,
			})

			resp, err := svc.Presign(context.Background(), PresignRequest{
				IdentityID:        serviceIdentityID,
				SourceKind:        SourceWeb,
				ThreadID:          "thread-1",
				FileName:          tc.fileName,
				MIMEType:          tc.mimeType,
				DeclaredSizeBytes: 10,
			})
			if err != nil {
				t.Fatalf("Presign() error = %v", err)
			}
			if !strings.HasPrefix(resp.Asset.ObjectKey, tc.want) {
				t.Fatalf("ObjectKey = %q, want the %q folder", resp.Asset.ObjectKey, tc.want)
			}
		})
	}
}

// storeUpload presigns req and puts body where the presign said, the way a browser does.
func storeUpload(t *testing.T, svc *Service, req PresignRequest, body string) Asset {
	t.Helper()
	req.IdentityID = serviceIdentityID
	req.SourceKind = SourceWeb
	req.DeclaredSizeBytes = int64(len(body))
	resp, err := svc.Presign(context.Background(), req)
	if err != nil {
		t.Fatalf("Presign() error = %v", err)
	}
	ref := objectstore.ObjectRef{Bucket: resp.Asset.ObjectBucket, Key: resp.Asset.ObjectKey}
	if _, err := svc.Objects.Put(context.Background(), ref, strings.NewReader(body), objectstore.PutOptions{
		MIMEType: req.MIMEType,
		Size:     int64(len(body)),
	}); err != nil {
		t.Fatalf("Put object: %v", err)
	}
	return resp.Asset
}

// The hint is the client's word; the name is what the ingest walker reads. A document presigned
// as a picture would be filed under media/, accepted unprocessed, and indexed anyway.
func TestFinalizeUnprocessedRefusesADocumentHintedAsAPicture(t *testing.T) {
	svc, store := newAssetServiceTestRig(t, Limits{MaxDocumentBytes: 100, MaxImageBytes: 100, MaxAudioBytes: 100})
	queue := &recordingProcessingQueue{}
	svc.ProcessingJobs = queue
	hinted := storeUpload(t, svc, PresignRequest{
		ThreadID: "thread-1", FileName: "manual.pdf", MIMEType: "image/png", ModalityHint: ModalityImage,
	}, "%PDF test")

	_, err := svc.FinalizeUnprocessed(context.Background(), serviceIdentityID, hinted.ID, ModalityImage)
	if !errors.Is(err, ErrWrongModality) {
		t.Fatalf("FinalizeUnprocessed() error = %v, want ErrWrongModality", err)
	}
	if got := store.assets[hinted.ID].Status; got == StatusAccepted {
		t.Fatalf("status = %q, want the document left unaccepted", got)
	}
	if queue.calls != 0 {
		t.Fatalf("processing enqueued %d times, want none", queue.calls)
	}
}

// undeletableStore is the fake object store with every delete failing, as an unreachable
// Garage would.
type undeletableStore struct{ objectstore.Store }

func (undeletableStore) Delete(context.Context, objectstore.ObjectRef) error {
	return errors.New("garage unreachable")
}

// A refusal drops the object no one will read, and a drop that failed used to vanish without a
// trace, leaving bytes behind with nothing to say so. It is now logged by asset id, never by
// name, and the refused row keeps the object's key: whatever retires the row removes the
// object with it. Both doors that refuse an upload share that one exit.
func TestServiceRefusalLogsAnObjectItCouldNotRemove(t *testing.T) {
	limits := Limits{MaxDocumentBytes: 5, MaxImageBytes: 5, MaxAudioBytes: 5}
	for name, refuse := range map[string]func(*testing.T, *Service) (Asset, error){
		"finalize of an oversized upload": func(t *testing.T, svc *Service) (Asset, error) {
			resp, err := svc.Presign(context.Background(), PresignRequest{
				IdentityID: serviceIdentityID, SourceKind: SourceWeb, ThreadID: "thread-1",
				FileName: "secret-plan.pdf", MIMEType: "application/pdf", DeclaredSizeBytes: 4,
			})
			if err != nil {
				t.Fatalf("Presign: %v", err)
			}
			if _, err := svc.Objects.Put(context.Background(), assetRef(resp.Asset),
				strings.NewReader("123456"), objectstore.PutOptions{Size: 6}); err != nil {
				t.Fatalf("Put: %v", err)
			}
			return svc.Finalize(context.Background(), serviceIdentityID, resp.Asset.ID)
		},
		"telegram file past its cap": func(_ *testing.T, svc *Service) (Asset, error) {
			return svc.IngestTelegramFile(context.Background(), TelegramIngestRequest{
				IdentityID: serviceIdentityID, ChatID: 42, MessageID: 7, FileID: "voice-file",
				FileName: "secret-plan.ogg", MIMEType: "audio/ogg", Modality: ModalityAudio,
				SizeBytes: 4, Reader: strings.NewReader("123456"),
			})
		},
	} {
		t.Run(name, func(t *testing.T) {
			svc, _ := newAssetServiceTestRig(t, limits)
			svc.Objects = undeletableStore{Store: svc.Objects}
			logs := captureWarnings(t)

			refused, err := refuse(t, svc)
			if !errors.Is(err, ErrAssetTooLarge) || refused.Status != StatusRefused {
				t.Fatalf("refusal = %s, %v; want refused with the size error", refused.Status, err)
			}
			if !objectExists(t, svc.Objects, refused) {
				t.Fatal("the object is gone although its delete failed")
			}
			logged := logs.String()
			if !strings.Contains(logged, "asset_id="+refused.ID) || !strings.Contains(logged, "garage unreachable") {
				t.Fatalf("log = %q, want a warning naming the asset and the cause", logged)
			}
			if strings.Contains(logged, "secret-plan") {
				t.Fatalf("log = %q, carries the file name", logged)
			}
		})
	}
}

// The browser writes a presigned upload's bytes, so Aura never sees a Put: the acceptance is
// where the ingest learns of the file. A refused upload is dropped, and only that is recorded.
func TestAcceptRecordsTheUpload(t *testing.T) {
	// Only an identity's own bucket is recorded: the rig's shared bucket has no ingest.
	identityBucket := func(svc *Service) {
		svc.IdentityObjects = fakeResolver{creds: objectstore.Credentials{Bucket: unitOwnerBucketA}}
		svc.PerIdentityStore = func(objectstore.Credentials) (objectstore.Store, error) { return svc.Objects, nil }
	}
	t.Run("accepted upload records its put", func(t *testing.T) {
		svc, _ := newAssetServiceTestRig(t, Limits{MaxDocumentBytes: 100, MaxImageBytes: 100, MaxAudioBytes: 100})
		svc.ProcessingJobs = &recordingProcessingQueue{}
		log := &recordingChangeLog{}
		svc.Changes = log
		identityBucket(svc)
		upload := storeUpload(t, svc, PresignRequest{ThreadID: "thread-1", FileName: "manual.pdf", MIMEType: "application/pdf"}, "%PDF test")

		if _, err := svc.Finalize(context.Background(), serviceIdentityID, upload.ID); err != nil {
			t.Fatalf("Finalize: %v", err)
		}
		want := []recordedChange{{identityID: serviceIdentityID, ref: assetRef(upload), eventName: objectstore.EventPut}}
		if got := log.recorded(); !slices.Equal(got, want) {
			t.Fatalf("recorded = %+v, want %+v", got, want)
		}
	})

	t.Run("refused upload records its delete only", func(t *testing.T) {
		svc, _ := newAssetServiceTestRig(t, Limits{MaxDocumentBytes: 5, MaxImageBytes: 5, MaxAudioBytes: 5})
		log := &recordingChangeLog{}
		svc.Changes = log
		identityBucket(svc)
		resp, err := svc.Presign(context.Background(), PresignRequest{
			IdentityID: serviceIdentityID, SourceKind: SourceWeb, ThreadID: "thread-1",
			FileName: "manual.pdf", MIMEType: "application/pdf", DeclaredSizeBytes: 4,
		})
		if err != nil {
			t.Fatalf("Presign: %v", err)
		}
		upload := resp.Asset
		if _, err := svc.Objects.Put(context.Background(), assetRef(upload), strings.NewReader("123456"), objectstore.PutOptions{Size: 6}); err != nil {
			t.Fatalf("Put: %v", err)
		}

		if _, err := svc.Finalize(context.Background(), serviceIdentityID, upload.ID); !errors.Is(err, ErrAssetTooLarge) {
			t.Fatalf("Finalize = %v, want ErrAssetTooLarge", err)
		}
		want := []recordedChange{{identityID: serviceIdentityID, ref: assetRef(upload), eventName: objectstore.EventDelete}}
		if got := log.recorded(); !slices.Equal(got, want) {
			t.Fatalf("recorded = %+v, want %+v", got, want)
		}
	})

	t.Run("shared bucket records nothing", func(t *testing.T) {
		svc, _ := newAssetServiceTestRig(t, Limits{MaxDocumentBytes: 100, MaxImageBytes: 100, MaxAudioBytes: 100})
		svc.ProcessingJobs = &recordingProcessingQueue{}
		log := &recordingChangeLog{}
		svc.Changes = log
		upload := storeUpload(t, svc, PresignRequest{ThreadID: "thread-1", FileName: "manual.pdf", MIMEType: "application/pdf"}, "%PDF test")

		if _, err := svc.Finalize(context.Background(), serviceIdentityID, upload.ID); err != nil {
			t.Fatalf("Finalize: %v", err)
		}
		if got := log.recorded(); len(got) != 0 {
			t.Fatalf("recorded = %+v, want nothing for the shared bucket", got)
		}
	})
}
