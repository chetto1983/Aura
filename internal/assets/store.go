package assets

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/chetto1983/aura/internal/db"
	"github.com/chetto1983/aura/internal/db/sqlc"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Store persists multimodal asset lifecycle state in Postgres.
//
// pool is the RLS carrier, not a second query handle: migration 0090 put a fail-closed
// floor on aura.assets, so every statement below runs inside a
// transaction that first binds app.current_identity. See withIdentity in
// store_identity.go.
type Store struct {
	q    *sqlc.Queries
	pool *pgxpool.Pool
}

// NewStore builds a Postgres-backed asset store.
//
// A *pgxpool.Pool is ALSO kept as the pool, so the Store can open the identity-scoped
// transactions aura.assets now requires. The only deployed call site
// (cmd/aura/document_processor_wiring.go) already passes one — which is why the signature
// does not change and no call site moves, the same reshape idempotency.New and
// documents.NewPostgresCatalogStore took. Any other DBTX is a handle the caller already
// owns and is responsible for scoping; it is used as-is.
func NewStore(db sqlc.DBTX) *Store {
	store := &Store{q: sqlc.New(db)}
	if pool, ok := db.(*pgxpool.Pool); ok {
		store.pool = pool
	}
	return store
}

// Create inserts a new presigned asset record.
func (s *Store) Create(ctx context.Context, req CreateRequest) (Asset, error) {
	identityID, err := db.ParseUUID("identity_id", req.IdentityID)
	if err != nil {
		return Asset{}, err
	}
	metadata, err := metadataJSON(req.Metadata)
	if err != nil {
		return Asset{}, err
	}
	return s.scopedRow(ctx, req.IdentityID, func(q *sqlc.Queries) (sqlc.AuraAssets, error) {
		return q.CreateAsset(ctx, sqlc.CreateAssetParams{
			IdentityID:        identityID,
			SourceKind:        string(req.SourceKind),
			SourceRef:         req.SourceRef,
			ToolCallID:        req.ToolCallID,
			ThreadID:          req.ThreadID,
			Scope:             string(req.Scope),
			Modality:          string(req.Modality),
			Status:            string(StatusPresigned),
			FileName:          req.FileName,
			MimeType:          req.MIMEType,
			DeclaredSizeBytes: req.DeclaredSizeBytes,
			ObjectBucket:      req.ObjectBucket,
			ObjectKey:         req.ObjectKey,
			Metadata:          metadata,
		})
	})
}

// ByObjectKey returns the non-deleted asset occupying an object key, or the driver's
// no-rows error when the key is free.
//
// The key is where the bytes live, and aura.assets holds it UNIQUE per identity, so this
// answers "is this object already ingested" -- which is the question a re-ingest asks.
func (s *Store) ByObjectKey(ctx context.Context, identityID, objectKey string) (Asset, error) {
	pgIdentityID, err := db.ParseUUID("identity_id", identityID)
	if err != nil {
		return Asset{}, err
	}
	return s.scopedRow(ctx, identityID, func(q *sqlc.Queries) (sqlc.AuraAssets, error) {
		return q.GetAssetByObjectKey(ctx, sqlc.GetAssetByObjectKeyParams{
			IdentityID: pgIdentityID,
			ObjectKey:  objectKey,
		})
	})
}

// AgentObjectKeys are the object keys of the files Aura delivered to the identity.
func (s *Store) AgentObjectKeys(ctx context.Context, identityID string) (keys []string, err error) {
	pgIdentityID, err := db.ParseUUID("identity_id", identityID)
	if err != nil {
		return nil, err
	}
	err = s.withIdentity(ctx, identityID, func(q *sqlc.Queries) error {
		var queryErr error
		keys, queryErr = q.AgentObjectKeys(ctx, pgIdentityID)
		return queryErr
	})
	return keys, err
}

// GetForIdentity returns a non-deleted asset by asset and identity id.
func (s *Store) GetForIdentity(ctx context.Context, id, identityID string) (Asset, error) {
	return s.scopedTarget(ctx, id, identityID,
		func(q *sqlc.Queries, pgID, pgIdentityID pgtype.UUID) (sqlc.AuraAssets, error) {
			return q.GetAssetForIdentity(ctx, sqlc.GetAssetForIdentityParams{
				ID:         pgID,
				IdentityID: pgIdentityID,
			})
		})
}

// ListForThread returns non-deleted assets in thread order.
func (s *Store) ListForThread(ctx context.Context, identityID, threadID string) ([]Asset, error) {
	pgIdentityID, err := db.ParseUUID("identity_id", identityID)
	if err != nil {
		return nil, err
	}
	return s.scopedRows(ctx, identityID, func(q *sqlc.Queries) ([]sqlc.AuraAssets, error) {
		return q.ListAssetsForThread(ctx, sqlc.ListAssetsForThreadParams{
			IdentityID: pgIdentityID,
			ThreadID:   threadID,
		})
	})
}

// ListInContext is ListForThread without what the chat held before its last /clear.
func (s *Store) ListInContext(ctx context.Context, identityID, threadID string) ([]Asset, error) {
	pgIdentityID, err := db.ParseUUID("identity_id", identityID)
	if err != nil {
		return nil, err
	}
	return s.scopedRows(ctx, identityID, func(q *sqlc.Queries) ([]sqlc.AuraAssets, error) {
		return q.ListAssetsInContext(ctx, sqlc.ListAssetsInContextParams{
			IdentityID: pgIdentityID,
			ThreadID:   threadID,
		})
	})
}

// ListRecent returns one page of the identity's usable assets of the given kinds, newest first,
// for the Studio pickers. beforeID is the last asset of the previous page, empty for the first;
// a malformed one names no asset and yields an empty page.
func (s *Store) ListRecent(
	ctx context.Context, identityID, beforeID string, modalities []Modality, limit int,
) ([]Asset, error) {
	pgIdentityID, err := db.ParseUUID("identity_id", identityID)
	if err != nil {
		return nil, err
	}
	var before pgtype.UUID
	if beforeID != "" {
		if before, err = db.ParseUUID("before id", beforeID); err != nil {
			return []Asset{}, nil
		}
	}
	kinds := make([]string, 0, len(modalities))
	for _, modality := range modalities {
		kinds = append(kinds, string(modality))
	}
	return s.scopedRows(ctx, identityID, func(q *sqlc.Queries) ([]sqlc.AuraAssets, error) {
		return q.ListRecentAssets(ctx, sqlc.ListRecentAssetsParams{
			IdentityID: pgIdentityID,
			Modalities: kinds,
			BeforeID:   before,
			RowLimit:   int32(limit), //nolint:gosec // the service clamps this to recentAssetsMax.
		})
	})
}

// ListForLibrary returns recent non-deleted library assets for one identity.
func (s *Store) ListForLibrary(ctx context.Context, identityID string, limit int) ([]Asset, error) {
	pgIdentityID, err := db.ParseUUID("identity_id", identityID)
	if err != nil {
		return nil, err
	}
	if limit <= 0 {
		limit = 30
	}
	return s.scopedRows(ctx, identityID, func(q *sqlc.Queries) ([]sqlc.AuraAssets, error) {
		return q.ListAssetsForLibrary(ctx, sqlc.ListAssetsForLibraryParams{
			IdentityID: pgIdentityID,
			Limit:      int32(limit), //nolint:gosec // caller caps this at a small catalog limit.
		})
	})
}

// MarkUploaded records object storage upload completion.
func (s *Store) MarkUploaded(ctx context.Context, id, identityID string, size int64, etag string) (Asset, error) {
	return s.scopedTarget(ctx, id, identityID,
		func(q *sqlc.Queries, pgID, pgIdentityID pgtype.UUID) (sqlc.AuraAssets, error) {
			return q.UpdateAssetUploaded(ctx, sqlc.UpdateAssetUploadedParams{
				ID:         pgID,
				IdentityID: pgIdentityID,
				SizeBytes:  size,
				ObjectEtag: etag,
			})
		})
}

// MarkAccepted records validation of an uploaded asset.
func (s *Store) MarkAccepted(ctx context.Context, id, identityID string, size int64, hash, mimeType string) (Asset, error) {
	return s.scopedTarget(ctx, id, identityID,
		func(q *sqlc.Queries, pgID, pgIdentityID pgtype.UUID) (sqlc.AuraAssets, error) {
			return q.UpdateAssetAccepted(ctx, sqlc.UpdateAssetAcceptedParams{
				ID:          pgID,
				IdentityID:  pgIdentityID,
				SizeBytes:   size,
				ContentHash: hash,
				MimeType:    mimeType,
			})
		})
}

// SetStatus records a lifecycle state transition and optional error fields.
func (s *Store) SetStatus(ctx context.Context, id, identityID string, status Status, code, message string) (Asset, error) {
	return s.scopedTarget(ctx, id, identityID,
		func(q *sqlc.Queries, pgID, pgIdentityID pgtype.UUID) (sqlc.AuraAssets, error) {
			return q.UpdateAssetStatus(ctx, sqlc.UpdateAssetStatusParams{
				ID:           pgID,
				IdentityID:   pgIdentityID,
				Status:       string(status),
				ErrorCode:    code,
				ErrorMessage: message,
			})
		})
}

// ErrNotRetryable is a retry of an asset whose processing did not fail: complete, still
// accepted or processing, deleted, or absent.
var ErrNotRetryable = errors.New("assets: only a failed, refused or canceled asset can be retried")

// ResetForRetry re-arms a failed, refused or canceled asset to accepted and clears its
// error and processing timestamps, in one statement guarded on that status.
func (s *Store) ResetForRetry(ctx context.Context, id, identityID string) (Asset, error) {
	asset, err := s.scopedTarget(ctx, id, identityID,
		func(q *sqlc.Queries, pgID, pgIdentityID pgtype.UUID) (sqlc.AuraAssets, error) {
			return q.ResetAssetForIngestionRetry(ctx, sqlc.ResetAssetForIngestionRetryParams{
				ID:         pgID,
				IdentityID: pgIdentityID,
			})
		})
	if errors.Is(err, pgx.ErrNoRows) {
		return Asset{}, ErrNotRetryable
	}
	return asset, err
}

// SetResult records processing output and clears prior error fields.
func (s *Store) SetResult(ctx context.Context, id, identityID string, result Result) (Asset, error) {
	metadata, err := metadataJSON(result.Metadata)
	if err != nil {
		return Asset{}, err
	}
	return s.scopedTarget(ctx, id, identityID,
		func(q *sqlc.Queries, pgID, pgIdentityID pgtype.UUID) (sqlc.AuraAssets, error) {
			return q.UpdateAssetResult(ctx, sqlc.UpdateAssetResultParams{
				ID:         pgID,
				IdentityID: pgIdentityID,
				Status:     string(result.Status),
				DocumentID: result.DocumentID,
				Summary:    result.Summary,
				Metadata:   metadata,
			})
		})
}

// Promote moves an asset into the operator library scope.
func (s *Store) Promote(ctx context.Context, id, identityID string) (Asset, error) {
	return s.scopedTarget(ctx, id, identityID,
		func(q *sqlc.Queries, pgID, pgIdentityID pgtype.UUID) (sqlc.AuraAssets, error) {
			return q.PromoteAssetToLibrary(ctx, sqlc.PromoteAssetToLibraryParams{
				ID:         pgID,
				IdentityID: pgIdentityID,
			})
		})
}

// Rearm sends a library row back to presigned for an upload that replaces its file. See
// RearmAssetForUpload: the row keeps its id and object key, and takes the new upload's name,
// type and declared size.
func (s *Store) Rearm(ctx context.Context, id, identityID string, req CreateRequest) (Asset, error) {
	return s.scopedTarget(ctx, id, identityID,
		func(q *sqlc.Queries, pgID, pgIdentityID pgtype.UUID) (sqlc.AuraAssets, error) {
			return q.RearmAssetForUpload(ctx, sqlc.RearmAssetForUploadParams{
				ID:                pgID,
				IdentityID:        pgIdentityID,
				FileName:          req.FileName,
				MimeType:          req.MIMEType,
				Modality:          string(req.Modality),
				DeclaredSizeBytes: req.DeclaredSizeBytes,
			})
		})
}

// AdoptIntoThread claims an asset that was presigned before its conversation existed.
// See AdoptAssetIntoThread: only a row with no thread yet is touched, so this can never
// move an attachment between conversations.
func (s *Store) AdoptIntoThread(ctx context.Context, id, identityID, threadID string) (Asset, error) {
	return s.scopedTarget(ctx, id, identityID,
		func(q *sqlc.Queries, pgID, pgIdentityID pgtype.UUID) (sqlc.AuraAssets, error) {
			return q.AdoptAssetIntoThread(ctx, sqlc.AdoptAssetIntoThreadParams{
				ID:         pgID,
				IdentityID: pgIdentityID,
				ThreadID:   threadID,
			})
		})
}

// BringIntoThread gives the conversation a file one of its background workers delivered, on the call
// that hands it over. See BringAgentAssetIntoThread for the files it refuses.
func (s *Store) BringIntoThread(ctx context.Context, id, identityID, threadID, toolCallID string) (Asset, error) {
	return s.scopedTarget(ctx, id, identityID,
		func(q *sqlc.Queries, pgID, pgIdentityID pgtype.UUID) (sqlc.AuraAssets, error) {
			return q.BringAgentAssetIntoThread(ctx, sqlc.BringAgentAssetIntoThreadParams{
				ID: pgID, IdentityID: pgIdentityID, ThreadID: threadID, ToolCallID: toolCallID,
			})
		})
}

// Delete marks an asset deleting: hidden from every read and write from now on, and left for
// Finalize once its object is gone.
func (s *Store) Delete(ctx context.Context, id, identityID string) (Asset, error) {
	return s.scopedTarget(ctx, id, identityID,
		func(q *sqlc.Queries, pgID, pgIdentityID pgtype.UUID) (sqlc.AuraAssets, error) {
			return q.SoftDeleteAsset(ctx, sqlc.SoftDeleteAssetParams{
				ID:         pgID,
				IdentityID: pgIdentityID,
			})
		})
}

// ListDeleting returns up to limit of the identity's deleting rows, oldest first.
func (s *Store) ListDeleting(ctx context.Context, identityID string, limit int) ([]Asset, error) {
	pgIdentityID, err := db.ParseUUID("identity_id", identityID)
	if err != nil {
		return nil, err
	}
	return s.scopedRows(ctx, identityID, func(q *sqlc.Queries) ([]sqlc.AuraAssets, error) {
		return q.ListDeletingAssets(ctx, sqlc.ListDeletingAssetsParams{
			IdentityID: pgIdentityID,
			Limit:      int32(limit), //nolint:gosec // DeleteSweep bounds this at deleteSweepBatch.
		})
	})
}

// RetireIdle marks deleting up to limit of the identity's rows in one of statuses untouched
// since before, oldest first, so the delete sweep finishes them like any other delete.
func (s *Store) RetireIdle(ctx context.Context, identityID string, statuses []Status, before time.Time, limit int) error {
	pgIdentityID, err := db.ParseUUID("identity_id", identityID)
	if err != nil {
		return err
	}
	names := make([]string, 0, len(statuses))
	for _, status := range statuses {
		names = append(names, string(status))
	}
	return s.withIdentity(ctx, identityID, func(q *sqlc.Queries) error {
		return q.RetireIdleAssets(ctx, sqlc.RetireIdleAssetsParams{
			IdentityID: pgIdentityID,
			Statuses:   names,
			Cutoff:     pgtype.Timestamptz{Time: before, Valid: true},
			RowLimit:   int32(limit), //nolint:gosec // DeleteSweep bounds this at deleteSweepBatch.
		})
	})
}

// Finalize ends a delete whose object is gone: the row leaves the table, or stays as a
// deleted tombstone when a media_job points at it. A row that is not deleting, including one
// a concurrent Finalize already removed, is left as it is.
func (s *Store) Finalize(ctx context.Context, id, identityID string) error {
	pgID, pgIdentityID, err := pgTarget(id, identityID)
	if err != nil {
		return err
	}
	return s.withIdentity(ctx, identityID, func(q *sqlc.Queries) error {
		removed, err := q.FinalizeAsset(ctx, sqlc.FinalizeAssetParams{ID: pgID, IdentityID: pgIdentityID})
		if err != nil || removed > 0 {
			return err
		}
		_, err = q.MarkAssetDeleted(ctx, sqlc.MarkAssetDeletedParams{ID: pgID, IdentityID: pgIdentityID})
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		return err
	})
}

func assetFromSQL(row sqlc.AuraAssets) (Asset, error) {
	metadata, err := metadataFromJSON(row.Metadata)
	if err != nil {
		return Asset{}, err
	}
	return Asset{
		ID:                row.ID.String(),
		IdentityID:        row.IdentityID.String(),
		SourceKind:        SourceKind(row.SourceKind),
		SourceRef:         row.SourceRef,
		ToolCallID:        row.ToolCallID,
		ThreadID:          row.ThreadID,
		Scope:             Scope(row.Scope),
		Modality:          Modality(row.Modality),
		Status:            Status(row.Status),
		FileName:          row.FileName,
		MIMEType:          row.MimeType,
		DeclaredSizeBytes: row.DeclaredSizeBytes,
		SizeBytes:         row.SizeBytes,
		ContentHash:       row.ContentHash,
		ObjectBucket:      row.ObjectBucket,
		ObjectKey:         row.ObjectKey,
		ObjectETag:        row.ObjectEtag,
		DocumentID:        row.DocumentID,
		Summary:           row.Summary,
		Metadata:          metadata,
		ErrorCode:         row.ErrorCode,
		ErrorMessage:      row.ErrorMessage,
		CreatedAt:         timeValue(row.CreatedAt),
		UploadedAt:        timeValue(row.UploadedAt),
		AcceptedAt:        timeValue(row.AcceptedAt),
		ProcessedAt:       timeValue(row.ProcessedAt),
		CompletedAt:       timeValue(row.CompletedAt),
		DeletedAt:         timeValue(row.DeletedAt),
		UpdatedAt:         timeValue(row.UpdatedAt),
	}, nil
}

func metadataJSON(metadata map[string]any) ([]byte, error) {
	if metadata == nil {
		metadata = map[string]any{}
	}
	out, err := json.Marshal(metadata)
	if err != nil {
		return nil, fmt.Errorf("asset metadata: %w", err)
	}
	return out, nil
}

func metadataFromJSON(data []byte) (map[string]any, error) {
	if len(data) == 0 {
		return map[string]any{}, nil
	}
	var metadata map[string]any
	if err := json.Unmarshal(data, &metadata); err != nil {
		return nil, fmt.Errorf("asset metadata: %w", err)
	}
	if metadata == nil {
		return map[string]any{}, nil
	}
	return metadata, nil
}

// pgTarget parses the (asset id, identity id) pair every targeted statement is addressed by.
func pgTarget(id, identityID string) (pgtype.UUID, pgtype.UUID, error) {
	pgID, err := db.ParseUUID("asset id", id)
	if err != nil {
		return pgtype.UUID{}, pgtype.UUID{}, err
	}
	pgIdentityID, err := db.ParseUUID("identity_id", identityID)
	if err != nil {
		return pgtype.UUID{}, pgtype.UUID{}, err
	}
	return pgID, pgIdentityID, nil
}

func timeValue(value pgtype.Timestamptz) time.Time {
	if !value.Valid {
		return time.Time{}
	}
	return value.Time
}
