package tools

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"path/filepath"

	"github.com/chetto1983/aura/internal/asciifold"
	"github.com/chetto1983/aura/internal/identityctx"
	"github.com/chetto1983/aura/internal/redact"
)

// AgentFile is a stored file as send_file delivers it again.
type AgentFile struct {
	FileName string
	MIMEType string
}

// AgentFiles is the library a background worker left its files in. The tools package must not import
// internal/assets, so the adapter lives in cmd/aura.
type AgentFiles interface {
	// OpenAgentFile opens one of the person's own files.
	OpenAgentFile(ctx context.Context, identityID, assetID string) (io.ReadCloser, AgentFile, error)
	// BringIntoThread makes the file this call's: its card is the call's, live and after a reload. It
	// refuses a file that neither the conversation nor one of its workers delivered.
	BringIntoThread(ctx context.Context, identityID, threadID, toolCallID, assetID string) error
}

// errAssetTooLarge is a stored file over the upload limit.
var errAssetTooLarge = errors.New("the file is over the upload limit")

// deliverAsset delivers a file a background worker already stored, without storing it again: the
// library keeps its one row. Every refusal reads the same, so that an id says nothing of a file that
// is another person's or gone.
func (s *SendFile) deliverAsset(ctx context.Context, assetID, caption string) ToolResult {
	path, file, size, err := s.stageAsset(ctx, assetID)
	if errors.Is(err, errAssetTooLarge) {
		return errorResult("file_too_large", "The file is over the 50 MB upload limit; it is in the user's document library (Documenti).")
	}
	if err != nil {
		slog.Warn("send_file: a stored file was not delivered", "asset_id", redact.Line(assetID), "err", redact.String(err.Error()))
		return errorResult("file_unreadable", "No file of this conversation could be read under that asset_id. Copy it exactly from the job's result.")
	}
	return deliveryResult(map[string]any{
		"path": path, "filename": file.FileName, "caption": asciifold.Caption(caption),
		"tool_call_id": ToolCallIDFromContext(ctx), "size_bytes": size,
		"asset_id": assetID, "mime_type": file.MIMEType,
	})
}

func (s *SendFile) stageAsset(ctx context.Context, assetID string) (path string, file AgentFile, size int64, err error) {
	owner := identityctx.IdentityID(ctx)
	call, ok := toolCallCtx(ctx)
	if s.Library == nil || owner == "" || !ok || call.sessionID == "" || call.toolCallID == "" {
		return "", AgentFile{}, 0, errors.New("no library is reachable from this call")
	}
	body, file, err := s.Library.OpenAgentFile(ctx, owner, assetID)
	if err != nil {
		return "", AgentFile{}, 0, err
	}
	defer func() { _ = body.Close() }()
	path, _, err = stageMedia(ctx, filepath.Ext(file.FileName), func(w io.Writer) error {
		copied, copyErr := io.Copy(w, io.LimitReader(body, maxSendFileBytes+1))
		if size = copied; copyErr == nil && size > maxSendFileBytes {
			return errAssetTooLarge
		}
		return copyErr
	})
	if err != nil {
		return "", AgentFile{}, 0, err
	}
	if err := s.Library.BringIntoThread(ctx, owner, call.sessionID, call.toolCallID, assetID); err != nil {
		discardStagedMedia(path)
		return "", AgentFile{}, 0, err
	}
	return path, file, size, nil
}
