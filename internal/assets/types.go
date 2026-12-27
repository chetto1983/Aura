// Package assets persists multimodal asset lifecycle state.
package assets

import (
	"io"
	"time"

	"github.com/chetto1983/aura/internal/objectstore"
)

// Status is the durable lifecycle state for a multimodal asset.
type Status string

// Asset lifecycle statuses: the full set the aura.assets status CHECK admits (migration
// 0136), kept whole on purpose, so a value the database accepts always has a name here.
//
// A delete marks a row StatusDeleting, with deleted_at, and then removes it from the table;
// StatusDeleted survives only as the tombstone of a row a media_job still points at (see
// Store.Finalize).
//
// This assets.Status lifecycle is DISTINCT from internal/documents.JobStatus
// (the wired document-ingest lifecycle: JobEmbedding, JobCanceled, etc.): the
// two share the string "canceled" but are different types in different packages
// and must not be conflated.
const (
	StatusCreated    Status = "created"
	StatusPresigned  Status = "presigned"
	StatusUploaded   Status = "uploaded"
	StatusAccepted   Status = "accepted"
	StatusProcessing Status = "processing"
	StatusComplete   Status = "complete"
	StatusFailed     Status = "failed"
	StatusRefused    Status = "refused"
	StatusDeleting   Status = "deleting"
	StatusDeleted    Status = "deleted"
	StatusCanceled   Status = "canceled"
)

// Modality describes the asset's content type class.
type Modality string

// Supported asset modalities.
const (
	ModalityDocument Modality = "document"
	ModalityImage    Modality = "image"
	ModalityAudio    Modality = "audio"
	ModalityVideo    Modality = "video"
	ModalityUnknown  Modality = "unknown"
)

// Scope describes where the asset is visible.
type Scope string

// Supported asset scopes.
const (
	ScopeThread  Scope = "thread"
	ScopeLibrary Scope = "library"
)

// SourceKind identifies where an asset upload was initiated.
type SourceKind string

// Supported asset source kinds.
const (
	SourceWeb       SourceKind = "web"
	SourceTelegram  SourceKind = "telegram"
	SourceCLI       SourceKind = "cli"
	SourceWorkspace SourceKind = "workspace"
	// SourceAgent marks an asset ingested from an agent-produced deliverable (send_file →
	// Garage, WEBART-01/D-06): first-class and distinguishable from human uploads.
	SourceAgent SourceKind = "agent"
)

// Asset is the API-facing view of a persisted multimodal asset record.
type Asset struct {
	ID                string         `json:"id"`
	IdentityID        string         `json:"identity_id"`
	SourceKind        SourceKind     `json:"source_kind"`
	SourceRef         string         `json:"source_ref"`
	ToolCallID        string         `json:"tool_call_id"` // the call that delivered an agent file (migration 0126)
	ThreadID          string         `json:"thread_id"`
	Scope             Scope          `json:"scope"`
	Modality          Modality       `json:"modality"`
	Status            Status         `json:"status"`
	FileName          string         `json:"file_name"`
	MIMEType          string         `json:"mime_type"`
	DeclaredSizeBytes int64          `json:"declared_size_bytes"`
	SizeBytes         int64          `json:"size_bytes"`
	ContentHash       string         `json:"content_hash"`
	ObjectBucket      string         `json:"object_bucket"`
	ObjectKey         string         `json:"object_key"`
	ObjectETag        string         `json:"object_etag"`
	DocumentID        string         `json:"document_id"`
	Summary           string         `json:"summary"`
	Metadata          map[string]any `json:"metadata"`
	ErrorCode         string         `json:"error_code"`
	ErrorMessage      string         `json:"error_message"`
	// No omitempty on the timestamps: encoding/json ignores it for struct values, so
	// it never suppressed anything and a zero time has always been serialised as
	// "0001-01-01T00:00:00Z". Dropping it is byte-identical; omitzero would instead
	// change the response shape for every not-yet-reached lifecycle stage.
	CreatedAt   time.Time `json:"created_at"`
	UploadedAt  time.Time `json:"uploaded_at"`
	AcceptedAt  time.Time `json:"accepted_at"`
	ProcessedAt time.Time `json:"processed_at"`
	CompletedAt time.Time `json:"completed_at"`
	DeletedAt   time.Time `json:"deleted_at"`
	UpdatedAt   time.Time `json:"updated_at"`
}

// CreateRequest carries the fields needed to create a presigned asset record.
type CreateRequest struct {
	IdentityID        string
	SourceKind        SourceKind
	SourceRef         string
	ToolCallID        string
	ThreadID          string
	Scope             Scope
	Modality          Modality
	FileName          string
	MIMEType          string
	DeclaredSizeBytes int64
	ObjectBucket      string
	ObjectKey         string
	Metadata          map[string]any
}

// Result carries processing output for an asset.
type Result struct {
	Status     Status
	DocumentID string
	Summary    string
	Metadata   map[string]any
}

// TelegramIngestRequest carries one Telegram media stream into the shared asset
// pipeline.
type TelegramIngestRequest struct {
	IdentityID string
	ThreadID   string
	ChatID     int64
	MessageID  int
	FileID     string
	FileName   string
	MIMEType   string
	Modality   Modality
	SizeBytes  int64
	Reader     io.Reader
}

// DocumentIngestRequest carries a document stream from a non-presigned ingress
// into the same durable object + asset + processing queue used by Web uploads.
// SourceRef is a stable, non-secret source locator; it must not be a transient
// staging path.
type DocumentIngestRequest struct {
	IdentityID string
	ThreadID   string
	SourceKind SourceKind
	SourceRef  string
	Title      string
	FileName   string
	MIMEType   string
	SizeBytes  int64
	Reader     io.Reader
}

// AgentIngestRequest carries one agent-produced deliverable (send_file host file) into the
// shared asset pipeline as a delivery-only, owned thread asset (WEBART-01/D-06). It mirrors
// TelegramIngestRequest minus the Telegram source-reference fields. SourceRef is optional:
// send_file leaves it empty, while durable producers use a namespaced stable key to make a
// retried delivery resolve the same asset row and object key. ToolCallID is the call that
// delivered the file: send_file sets it, producers outside a tool call leave it empty. The
// caller opens the host file and closes the Reader after ingest. BoxPath is the /workspace path
// a send_file delivery came from; it is recorded in the asset's metadata so deliveries of one path
// read as versions of one artifact. Empty for a file with no box path. Folder is where the object
// goes when the file's kind does not say, as a helper's report (objectstore.FolderReports).
type AgentIngestRequest struct {
	IdentityID string
	ThreadID   string
	SourceRef  string
	ToolCallID string
	BoxPath    string
	Folder     objectstore.AssetFolder
	FileName   string
	MIMEType   string
	Modality   Modality
	SizeBytes  int64
	Reader     io.Reader
}
