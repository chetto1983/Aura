//nolint:revive // Internal asset service API is exported for AG-UI and CLI wiring.
package assets

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"mime"
	"path"
	"path/filepath"
	"strings"
	"time"

	"github.com/chetto1983/aura/internal/identityctx"
	"github.com/chetto1983/aura/internal/objectstore"
	"github.com/google/uuid"
)

type StoreBackend interface {
	Create(context.Context, CreateRequest) (Asset, error)
	GetForIdentity(context.Context, string, string) (Asset, error)
	// ByObjectKey(ctx, identityID, objectKey) finds the row already occupying an object
	// key, which is what a duplicate-key insert means: the object is ingested already.
	ByObjectKey(context.Context, string, string) (Asset, error)
	ListForThread(context.Context, string, string) ([]Asset, error)
	// ListInContext(ctx, identityID, threadID) lists what the model may be told of: the thread's
	// assets since its last /clear.
	ListInContext(context.Context, string, string) ([]Asset, error)
	ListForLibrary(context.Context, string, int) ([]Asset, error)
	// ListRecent(ctx, identityID, beforeID, modalities, limit) lists one page of the identity's
	// usable assets of those kinds from any thread or none, newest first: what a Studio offers
	// to pick. beforeID is the last asset of the previous page, empty for the first.
	ListRecent(context.Context, string, string, []Modality, int) ([]Asset, error)
	MarkUploaded(context.Context, string, string, int64, string) (Asset, error)
	MarkAccepted(context.Context, string, string, int64, string, string) (Asset, error)
	SetStatus(context.Context, string, string, Status, string, string) (Asset, error)
	// ResetForRetry(ctx, id, identityID) re-arms a failed, refused or canceled asset to
	// accepted. Any other status, or no such asset, is ErrNotRetryable.
	ResetForRetry(context.Context, string, string) (Asset, error)
	SetResult(context.Context, string, string, Result) (Asset, error)
	Promote(context.Context, string, string) (Asset, error)
	// AdoptIntoThread(ctx, id, identityID, threadID) claims an asset presigned before its
	// conversation existed. Only an unclaimed row is touched.
	AdoptIntoThread(context.Context, string, string, string) (Asset, error)
	// BringIntoThread(ctx, id, identityID, threadID, toolCallID) gives a conversation a file one of
	// its background workers delivered.
	BringIntoThread(context.Context, string, string, string, string) (Asset, error)
	// Rearm(ctx, id, identityID, req) sends a library row back to presigned for an upload
	// that replaces its file, with req's name, type and declared size.
	Rearm(context.Context, string, string, CreateRequest) (Asset, error)
	// Delete(ctx, id, identityID) marks the row deleting; Finalize(ctx, id, identityID) ends
	// that delete once the object is gone; ListDeleting(ctx, identityID, limit) finds the
	// deletes left unfinished, oldest first (see service_delete.go).
	// RetireIdle(ctx, identityID, statuses, before, limit) marks deleting the rows in one of
	// statuses untouched since before (see delete_sweep.go).
	Delete(context.Context, string, string) (Asset, error)
	Finalize(context.Context, string, string) error
	ListDeleting(context.Context, string, int) ([]Asset, error)
	RetireIdle(context.Context, string, []Status, time.Time, int) error
}

type ProcessingJobQueue interface {
	EnqueueAssetProcessing(context.Context, Asset) error
}

var _ StoreBackend = (*Store)(nil)

type Service struct {
	Store   StoreBackend
	Objects objectstore.Store
	// IdentityObjects + PerIdentityStore route each object op through the per-identity
	// credential resolver (D-08): an identity's bytes land in ITS OWN bucket under ITS OWN
	// key. Both nil → the shared Objects store handles every op (backward compat).
	IdentityObjects  ObjectResolver
	PerIdentityStore StoreFactory
	// Changes records every write to an identity's bucket for the ingest. Nil records none.
	Changes objectstore.ChangeLog
	// DocumentScope answers which of a thread's documents the index actually holds, which is
	// what decides the knowledge catalog now that the status column cannot. Optional: nil
	// advertises nothing, which is the honest answer when there is no index to ask.
	DocumentScope  DocumentScopeResolver
	Processors     ProcessorSet
	ProcessingJobs ProcessingJobQueue
	Limits         Limits
	Bucket         string
	PresignTTL     time.Duration
}

// objectsFor resolves the object Store + bucket for the identity carried on ctx (the caller
// stamps the asset owner). A nil resolver/factory → the shared store+bucket.
func (s *Service) objectsFor(ctx context.Context) (objectstore.Store, string, error) {
	return resolveObjects(ctx, s.IdentityObjects, s.PerIdentityStore, s.Objects, s.Bucket, s.Changes)
}

type PresignRequest struct {
	IdentityID        string     `json:"identity_id"`
	SourceKind        SourceKind `json:"source_kind"`
	PublicBase        string     `json:"-"`
	ThreadID          string     `json:"thread_id"`
	Scope             Scope      `json:"scope"`
	FileName          string     `json:"file_name"`
	MIMEType          string     `json:"mime_type"`
	DeclaredSizeBytes int64      `json:"size_bytes"`
	ModalityHint      Modality   `json:"modality_hint"`
}

type PresignResponse struct {
	Asset  Asset                    `json:"asset"`
	Upload objectstore.PresignedPut `json:"upload"`
}

func (s *Service) Presign(ctx context.Context, req PresignRequest) (PresignResponse, error) {
	if s.Store == nil || s.Objects == nil {
		return PresignResponse{}, fmt.Errorf("asset service is not configured")
	}
	name := cleanFileName(req.FileName)
	mimeType := normalizeMIME(req.MIMEType, name)
	modality := req.ModalityHint
	if modality == "" || modality == ModalityUnknown {
		modality = InferModality(name, mimeType)
	}
	if err := s.Limits.Validate(modality, name, req.DeclaredSizeBytes); err != nil {
		return PresignResponse{}, err
	}
	scope := req.Scope
	if scope == "" {
		scope = ScopeThread
	}
	if scope != ScopeThread && scope != ScopeLibrary {
		return PresignResponse{}, fmt.Errorf("unsupported asset scope %q", scope)
	}
	objects, bucket, err := s.objectsFor(identityctx.WithIdentityID(ctx, req.IdentityID))
	if err != nil {
		return PresignResponse{}, err
	}
	place := objectstore.PlaceAsset(objectAssetID(scope, req.IdentityID, "", name), name, folderFor(modality))
	key := place.Key
	create := CreateRequest{
		IdentityID:        req.IdentityID,
		SourceKind:        req.SourceKind,
		ThreadID:          req.ThreadID,
		Scope:             scope,
		Modality:          modality,
		FileName:          name,
		MIMEType:          mimeType,
		DeclaredSizeBytes: req.DeclaredSizeBytes,
		ObjectBucket:      bucket,
		ObjectKey:         key,
		Metadata:          map[string]any{},
	}
	asset, err := s.Store.Create(ctx, create)
	if err != nil {
		if asset, err = s.replaceLibraryFile(ctx, create, err); err != nil {
			return PresignResponse{}, err
		}
	}
	upload, err := objects.PresignPut(ctx, objectstore.PresignPutRequest{
		Ref:        objectstore.ObjectRef{Bucket: bucket, Key: key},
		MIMEType:   asset.MIMEType,
		Size:       req.DeclaredSizeBytes,
		Metadata:   place.Metadata,
		ExpiresIn:  s.ttl(),
		PublicBase: req.PublicBase,
	})
	if err != nil {
		return PresignResponse{}, err
	}
	return PresignResponse{Asset: asset, Upload: upload}, nil
}

// folderFor sends pictures, clips and sounds to their own tree and everything else to the
// documents one. A person browsing the bucket found one bag of ids: a PDF they wrote, a screenshot they
// pasted and a clip a model generated all landed in `chat/`, which says nothing about any of
// them. Media is browsed, reused as a generation input and edited, so it is its own folder;
// documents keep theirs, because the index sweep and the file cards already look there.
//
// Only new uploads move. Every existing object keeps the key its row records, which is the
// key every read already uses, so nothing has to be migrated or re-uploaded.
func folderFor(modality Modality) objectstore.AssetFolder {
	switch modality {
	case ModalityImage, ModalityVideo, ModalityAudio:
		return objectstore.FolderMedia
	default:
		return objectstore.FolderChat
	}
}

// recentAssetsMax bounds a Studio picker's page.
const recentAssetsMax = 48

// ListRecent lists one page of the identity's usable assets of the given kinds, newest first,
// for a Studio picker; beforeID is the last asset of the previous page, empty for the first.
func (s *Service) ListRecent(
	ctx context.Context, identityID, beforeID string, modalities []Modality, limit int,
) ([]Asset, error) {
	if s.Store == nil {
		return nil, fmt.Errorf("asset service is not configured")
	}
	return s.Store.ListRecent(ctx, identityID, beforeID, modalities, min(max(limit, 1), recentAssetsMax))
}

func (s *Service) GetForIdentity(ctx context.Context, id, identityID string) (Asset, error) {
	if s.Store == nil {
		return Asset{}, fmt.Errorf("asset service is not configured")
	}
	return s.Store.GetForIdentity(ctx, id, identityID)
}

// OpenForIdentity resolves the owner-scoped asset (an error → 404 on miss / not-owned upstream,
// D-12) and opens its per-identity object body for streaming. The GetForIdentity ownership gate
// runs BEFORE any object-store read, so a non-owner never reaches the store (T-IDOR). It returns a
// stream-through ReadCloser, never a presigned/direct store URL (D-09); the caller closes it.
func (s *Service) OpenForIdentity(ctx context.Context, id, identityID string) (io.ReadCloser, Asset, error) {
	objects, asset, err := s.ownedObject(ctx, id, identityID)
	if err != nil {
		return nil, Asset{}, err
	}
	rc, _, err := objects.Get(ctx, assetRef(asset))
	return rc, asset, err
}

// OpenSeekableForIdentity is OpenForIdentity for Range streaming: the same ownership gate, then
// one Head of the owner's object, so a missing object fails here exactly as download's Get does,
// then a reader that opens the object at whatever offset it is read from.
func (s *Service) OpenSeekableForIdentity(ctx context.Context, id, identityID string) (*objectstore.SeekableObject, Asset, error) {
	objects, asset, err := s.ownedObject(ctx, id, identityID)
	if err != nil {
		return nil, Asset{}, err
	}
	object, err := objectstore.OpenSeekableObject(ctx, objects, assetRef(asset))
	if err != nil {
		return nil, Asset{}, err
	}
	return object, asset, nil
}

func (s *Service) ownedObject(ctx context.Context, id, identityID string) (objectstore.Store, Asset, error) {
	asset, err := s.GetForIdentity(ctx, id, identityID)
	if err != nil {
		return nil, Asset{}, err
	}
	objects, _, err := s.objectsFor(identityctx.WithIdentityID(ctx, identityID))
	if err != nil {
		return nil, Asset{}, err
	}
	return objects, asset, nil
}

func assetRef(asset Asset) objectstore.ObjectRef {
	return objectstore.ObjectRef{Bucket: asset.ObjectBucket, Key: asset.ObjectKey}
}

func (s *Service) ListForThread(ctx context.Context, identityID, threadID string) ([]Asset, error) {
	if s.Store == nil {
		return nil, fmt.Errorf("asset service is not configured")
	}
	return s.Store.ListForThread(ctx, identityID, threadID)
}

func (s *Service) ListForLibrary(ctx context.Context, identityID string, limit int) ([]Asset, error) {
	if s.Store == nil {
		return nil, fmt.Errorf("asset service is not configured")
	}
	if limit <= 0 || limit > maxCatalogDocs {
		limit = maxCatalogDocs
	}
	return s.Store.ListForLibrary(ctx, identityID, limit)
}

func (s *Service) Promote(ctx context.Context, identityID, assetID string) (Asset, error) {
	if s.Store == nil {
		return Asset{}, fmt.Errorf("asset service is not configured")
	}
	return s.Store.Promote(ctx, assetID, identityID)
}

// AdoptIntoThread claims an asset that was presigned before its conversation existed.
func (s *Service) AdoptIntoThread(ctx context.Context, identityID, assetID, threadID string) (Asset, error) {
	if s.Store == nil {
		return Asset{}, fmt.Errorf("asset service is not configured")
	}
	return s.Store.AdoptIntoThread(ctx, assetID, identityID, threadID)
}

// BringIntoThread gives the conversation a file one of its background workers delivered, on the call
// that hands it to the person. Any other file is refused as one not there.
func (s *Service) BringIntoThread(ctx context.Context, identityID, assetID, threadID, toolCallID string) (Asset, error) {
	if s.Store == nil {
		return Asset{}, fmt.Errorf("asset service is not configured")
	}
	return s.Store.BringIntoThread(ctx, assetID, identityID, threadID, toolCallID)
}

func (s *Service) Retry(ctx context.Context, identityID, assetID string) (Asset, error) {
	if s.Store == nil {
		return Asset{}, fmt.Errorf("asset service is not configured")
	}
	asset, err := s.Store.ResetForRetry(ctx, assetID, identityID)
	if err != nil {
		return Asset{}, err
	}
	if err := s.enqueueProcessing(ctx, asset); err != nil {
		updated, _ := s.Store.SetStatus(ctx, asset.ID, identityID, StatusFailed, "processing_enqueue_failed", err.Error())
		return updated, err
	}
	return asset, nil
}

// ProcessAccepted runs the processor for an already accepted asset.
func (s *Service) ProcessAccepted(ctx context.Context, identityID, assetID string) (Asset, error) {
	if s.Store == nil {
		return Asset{}, fmt.Errorf("asset service is not configured")
	}
	asset, err := s.Store.GetForIdentity(ctx, assetID, identityID)
	if err != nil {
		return Asset{}, err
	}
	switch asset.Status {
	case StatusAccepted, StatusProcessing:
		return s.processAsset(ctx, asset)
	case StatusFailed:
		// A failed handler leaves both the job queued for retry and the asset in
		// failed state. Re-arm the asset only after the durable worker has claimed
		// that retry; otherwise the next attempt would reject itself before the
		// processor can recover.
		asset, err = s.Store.SetStatus(ctx, asset.ID, identityID, StatusAccepted, "", "")
		if err != nil {
			return Asset{}, err
		}
		return s.processAsset(ctx, asset)
	case StatusComplete:
		return asset, nil
	default:
		return Asset{}, fmt.Errorf("asset %s is %s, not accepted for processing", asset.ID, asset.Status)
	}
}

// IngestTelegramFile ingests one Telegram media stream as an owned, thread-scoped asset. It
// enforces the per-modality Limits cap and routes the accepted asset through the processing
// pipeline (embeddings / knowledge indexing) — see ingestObject (ingest_agent.go) for the shared
// orchestration and IngestAgentFile for the delivery-only variant that skips both.
func (s *Service) IngestTelegramFile(ctx context.Context, req TelegramIngestRequest) (Asset, error) {
	if s.Store == nil || s.Objects == nil {
		return Asset{}, fmt.Errorf("asset service is not configured")
	}
	if req.Reader == nil {
		return Asset{}, fmt.Errorf("telegram asset reader is nil")
	}
	sourceRef, err := telegramSourceRef(req)
	if err != nil {
		return Asset{}, err
	}
	scope := ScopeThread
	if req.Modality == ModalityDocument || (req.Modality == "" && InferModality(req.FileName, req.MIMEType) == ModalityDocument) {
		scope = ScopeLibrary
	}
	return s.ingestObject(ctx, objectIngest{
		identityID:    req.IdentityID,
		threadID:      req.ThreadID,
		sourceKind:    SourceTelegram,
		sourceRef:     sourceRef,
		fileName:      req.FileName,
		mimeType:      req.MIMEType,
		modality:      req.Modality,
		sizeBytes:     req.SizeBytes,
		reader:        req.Reader,
		scope:         scope,
		enforceLimits: true,
		process:       true,
	})
}

// IngestDocument stores a non-presigned document under its owner's Garage
// credentials and enqueues the accepted asset for durable processing. It is the
// canonical ingress used by CLI and workspace indexing; callers may delete their
// local staging copy after this method returns.
func (s *Service) IngestDocument(ctx context.Context, req DocumentIngestRequest) (Asset, error) {
	if req.Reader == nil {
		return Asset{}, fmt.Errorf("document asset reader is nil")
	}
	if req.SourceKind == "" {
		return Asset{}, fmt.Errorf("document source kind is required")
	}
	metadata := map[string]any{}
	if title := strings.TrimSpace(req.Title); title != "" {
		metadata["title"] = title
	}
	return s.ingestObject(ctx, objectIngest{
		identityID:    req.IdentityID,
		threadID:      req.ThreadID,
		sourceKind:    req.SourceKind,
		sourceRef:     req.SourceRef,
		fileName:      req.FileName,
		mimeType:      req.MIMEType,
		modality:      ModalityDocument,
		sizeBytes:     req.SizeBytes,
		reader:        req.Reader,
		scope:         ScopeLibrary,
		metadata:      metadata,
		enforceLimits: true,
		process:       true,
	})
}

func (s *Service) enqueueProcessing(ctx context.Context, asset Asset) error {
	if s.ProcessingJobs == nil {
		return nil
	}
	return s.ProcessingJobs.EnqueueAssetProcessing(ctx, asset)
}

func (s *Service) processAsset(ctx context.Context, asset Asset) (Asset, error) {
	processor := s.Processors.For(asset.Modality)
	if processor == nil {
		return s.Store.SetStatus(ctx, asset.ID, asset.IdentityID, StatusComplete, "", "")
	}
	processing, err := s.Store.SetStatus(ctx, asset.ID, asset.IdentityID, StatusProcessing, "", "")
	if err != nil {
		return Asset{}, err
	}
	result, err := processor.ProcessAsset(ctx, processing)
	if err != nil {
		failed, setErr := s.Store.SetStatus(
			ctx, processing.ID, processing.IdentityID, StatusFailed,
			ProcessorFailedCode, err.Error())
		if setErr != nil {
			return Asset{}, setErr
		}
		return failed, err
	}
	if result.Status == "" {
		result.Status = StatusComplete
	}
	return s.Store.SetResult(ctx, processing.ID, processing.IdentityID, result)
}

func telegramSourceRef(req TelegramIngestRequest) (string, error) {
	payload := struct {
		ChatID    int64  `json:"chat_id"`
		MessageID int    `json:"message_id"`
		FileID    string `json:"file_id"`
	}{
		ChatID:    req.ChatID,
		MessageID: req.MessageID,
		FileID:    req.FileID,
	}
	b, err := json.Marshal(payload)
	if err != nil {
		return "", err
	}
	return string(b), nil
}

func (s *Service) hashAndSniff(ctx context.Context, objects objectstore.Store, ref objectstore.ObjectRef, fileName string) (string, string, error) {
	rc, attrs, err := objects.Get(ctx, ref)
	if err != nil {
		return "", "", err
	}
	defer func() { _ = rc.Close() }()
	h := sha256.New()
	if _, err = io.Copy(h, rc); err != nil {
		return "", "", err
	}
	mimeType := attrs.MIMEType
	if mimeType == "" {
		mimeType = normalizeMIME("", fileName)
	}
	return hex.EncodeToString(h.Sum(nil)), mimeType, nil
}

func (s *Service) ttl() time.Duration {
	if s.PresignTTL > 0 {
		return s.PresignTTL
	}
	return 10 * time.Minute
}

func cleanFileName(raw string) string {
	name := strings.TrimSpace(raw)
	name = strings.ReplaceAll(name, "\\", "/")
	name = path.Base(name)
	if name == "." || name == "/" || name == "" {
		return "upload.bin"
	}
	return name
}

func normalizeMIME(raw, fileName string) string {
	if raw = strings.TrimSpace(raw); raw != "" {
		return raw
	}
	if mt := mime.TypeByExtension(strings.ToLower(filepath.Ext(fileName))); mt != "" {
		return mt
	}
	return "application/octet-stream"
}

func newAssetID() string {
	return uuid.NewString()
}
