package agui

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"image"
	_ "image/gif"  // the formats a card draws
	_ "image/jpeg" // (drawnTypes)
	_ "image/png"
	"net/http"
	"slices"
	"strconv"
	"time"

	"github.com/google/uuid"
	_ "golang.org/x/image/webp"

	"github.com/chetto1983/aura/internal/agent/tools"
	"github.com/chetto1983/aura/internal/approvaltext"
	"github.com/chetto1983/aura/internal/askuser"
	"github.com/chetto1983/aura/internal/toolapprovals"
)

// approvalFileRoute is a picture of a card: the n-th file of the call that waits, from 0.
const approvalFileRoute = "GET /api/approvals/{token}/files/{n}"

// drawnTypes are the pictures a card draws. None can hold a script: an SVG can, and is not one.
var drawnTypes = []string{"image/png", "image/jpeg", "image/webp", "image/gif"}

// maxPicturePixels is the largest picture a card draws, 160 pixels high on a phone; past it the card
// shows the file's name and size. Its weight is what a call can send (mcp.MaxFileBytes).
const maxPicturePixels = 64_000_000

// pictureReadTimeout bounds a picture's read from the box. Its wait for a place has no limit of its own:
// it lasts as long as the page asks.
var pictureReadTimeout = 30 * time.Second

// pictureWriteTimeout bounds its way to the page: a phone that stopped reading gives the place back.
var pictureWriteTimeout = time.Minute

// picturePlaces bounds the pictures in memory at once, from the read until the last byte has left. It is
// not the slot of the calls that send files: a slow send would leave every card without its pictures.
var picturePlaces = make(chan struct{}, 2)

// handleApprovalFile answers a picture of a card that waits for the caller. Which file it is comes from
// the record of the call, never from the card, and it is served only while it is the one the card showed:
// 409 once it changed. Anything a card does not draw is 404, whether it is foreign, unknown, decided or no
// picture. A box that is asleep is started, as the accept would start it.
func (s *Server) handleApprovalFile(w http.ResponseWriter, r *http.Request) {
	token := r.PathValue("token")
	n, err := strconv.Atoi(r.PathValue("n"))
	if _, malformed := uuid.Parse(token); malformed != nil || err != nil {
		http.Error(w, "file not found", http.StatusNotFound)
		return
	}
	if s.approvals == nil || s.toolApprovalCalls == nil || s.policyTools == nil {
		http.Error(w, "approvals read not available", http.StatusServiceUnavailable)
		return
	}
	pending, ok := s.ownedPendingApproval(w, r, token)
	if !ok {
		return
	}
	shown := approvaltext.FilesFromContext(pending.ResumeContext)
	if n < 0 || n >= len(shown) || !slices.Contains(drawnTypes, shown[n].MIME) {
		http.Error(w, "file not found", http.StatusNotFound)
		return
	}
	binder, args, err := s.parkedFiles(r.Context(), pending)
	if err != nil {
		http.Error(w, sanitizeErr(err), http.StatusInternalServerError)
		return
	}
	if binder == nil {
		http.Error(w, "file not found", http.StatusNotFound)
		return
	}
	servePicture(w, r, pending.ConversationID, shown[n], func(ctx context.Context) ([]byte, error) {
		return binder.ReadCallFile(ctx, args, n)
	})
}

// servePicture answers the picture read gives, if it is still the one the card showed.
func servePicture(w http.ResponseWriter, r *http.Request, conversationID string, shown approvaltext.CardFile, read func(context.Context) ([]byte, error)) {
	ctx := scopedCtx(r.Context())
	select {
	case picturePlaces <- struct{}{}:
		defer func() { <-picturePlaces }()
	case <-ctx.Done():
		http.Error(w, "the file could not be read", http.StatusServiceUnavailable)
		return
	}
	ctx, cancel := context.WithTimeout(ctx, pictureReadTimeout)
	defer cancel()
	data, err := read(ctx)
	_, wrong := errors.AsType[tools.WrongFileError](err)
	switch {
	case wrong, err == nil && approvaltext.FileDigest(data) != shown.SHA256:
		http.Error(w, "the file changed", http.StatusConflict)
	case err != nil:
		warnSnapshotRead("agui: read a card's picture", conversationID, err)
		http.Error(w, "the file could not be read", http.StatusServiceUnavailable)
	case !drawable(data):
		http.Error(w, "file not found", http.StatusNotFound)
	default:
		w.Header().Set("Content-Type", shown.MIME)
		w.Header().Set("Content-Length", strconv.Itoa(len(data)))
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		// The server takes it off once the answer has ended.
		_ = http.NewResponseController(w).SetWriteDeadline(time.Now().Add(pictureWriteTimeout))
		_, _ = w.Write(data)
	}
}

// parkedFiles finds the call that waits behind the pause: the tool that reads its files and the
// arguments that name them. A nil tool is a record that no longer waits, or a tool that is gone or takes
// no files.
func (s *Server) parkedFiles(ctx context.Context, pending askuser.Pending) (tools.FileBinder, json.RawMessage, error) {
	open, err := s.toolApprovalCalls.Open(ctx, scopedIdentityID(ctx), pending.ConversationID)
	if err != nil {
		return nil, nil, err
	}
	at := slices.IndexFunc(open, func(rec toolapprovals.Record) bool {
		return rec.PauseToken == pending.Token && rec.Status == toolapprovals.StatusPending
	})
	if at < 0 {
		return nil, nil, nil
	}
	for _, tool := range s.policyTools.All() {
		if tool.Spec().Name == open[at].ToolName {
			binder, _ := tool.(tools.FileBinder)
			return binder, open[at].ExecuteArgs, nil
		}
	}
	return nil, nil, nil
}

// drawable is whether data reads as a picture, and one a phone can hold: a few bytes can say they are
// 50,000 pixels wide.
func drawable(data []byte) bool {
	size, _, err := image.DecodeConfig(bytes.NewReader(data))
	return err == nil && int64(size.Width)*int64(size.Height) <= maxPicturePixels
}
