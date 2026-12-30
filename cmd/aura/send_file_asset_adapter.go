package main

import (
	"context"
	"io"
	"os"

	"github.com/chetto1983/aura/internal/agent/tools"
	"github.com/chetto1983/aura/internal/assets"
)

// sendFileAssetAdapter bridges send_file's primitive-typed tools.AssetDeliverer seam to the
// concrete *assets.Service (WEBART-01). cmd/aura is the ONLY package importing both tools and
// assets, so the adapter lives here — the substrate (internal/agent/tools) never learns the
// concrete service exists. It is wired onto the retained SendFile handle at serve boot
// (serve.go, after buildAssetService).
type sendFileAssetAdapter struct{ svc *assets.Service }

// Compile-time proof the adapter satisfies the tool's seam.
var (
	_ tools.AssetDeliverer = sendFileAssetAdapter{}
	_ tools.AgentFiles     = sendFileAssetAdapter{}
)

// IngestAgentDelivery opens the (already send_file-workspace-fenced + 50-MiB-gated) host file and
// ingests its bytes as an owned, thread-scoped asset via IngestAgentFile, returning the created
// asset id. It is best-effort at the call site: any error makes send_file degrade to a path-only
// descriptor (D-02), so the returned error never wedges the turn.
func (a sendFileAssetAdapter) IngestAgentDelivery(ctx context.Context, d tools.AgentDelivery) (string, error) {
	f, err := os.Open(d.HostPath) //nolint:gosec // hostPath is already workspace-fenced + size-gated by send_file before this call.
	if err != nil {
		return "", err
	}
	defer func() { _ = f.Close() }()
	asset, err := a.svc.IngestAgentFile(ctx, assets.AgentIngestRequest{
		IdentityID: d.IdentityID,
		ThreadID:   d.ThreadID,
		ToolCallID: d.ToolCallID,
		BoxPath:    d.BoxPath,
		FileName:   d.FileName,
		MIMEType:   d.MIMEType,
		SizeBytes:  d.Size,
		Reader:     f,
	})
	if err != nil {
		return "", err
	}
	return asset.ID, nil
}

// OpenAgentFile opens one of the person's own files, whichever conversation it is of: BringIntoThread
// is what refuses one that is not this conversation's.
func (a sendFileAssetAdapter) OpenAgentFile(ctx context.Context, identityID, assetID string) (io.ReadCloser, tools.AgentFile, error) {
	body, asset, err := a.svc.OpenForIdentity(ctx, assetID, identityID)
	if err != nil {
		return nil, tools.AgentFile{}, err
	}
	return body, tools.AgentFile{FileName: asset.FileName, MIMEType: asset.MIMEType}, nil
}

func (a sendFileAssetAdapter) BringIntoThread(ctx context.Context, identityID, threadID, toolCallID, assetID string) error {
	_, err := a.svc.BringIntoThread(ctx, identityID, assetID, threadID, toolCallID)
	return err
}
