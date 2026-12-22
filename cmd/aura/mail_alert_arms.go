package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/chetto1983/aura/internal/gofermail"

	"github.com/chetto1983/aura/internal/agent/tools"
	"github.com/chetto1983/aura/internal/documents"
	"github.com/chetto1983/aura/internal/identityctx"
	"github.com/chetto1983/aura/internal/mailalert"
)

// mailAlertArmTimeout bounds one lookup, as callMemoryToolText bounds a memory call: a lookup that
// hangs counts as an arm error and the run goes on.
const mailAlertArmTimeout = 20 * time.Second

// openMailAlertArm opens the arm's source once for the run: the identity's memory mount, or the
// document library the agent's document_search reads, as `aura docs search` opens it.
func openMailAlertArm(ctx context.Context, name string) (mailalert.ArmLookup, func(), error) {
	switch name {
	case mailalert.ArmMemory:
		server, err := sharedMemoryServerName()
		if err != nil {
			return nil, nil, err
		}
		caller, closeSession, err := openMountCaller(server)(ctx)
		if err != nil {
			return nil, nil, err
		}
		return boundedLookup(memoryArmLookup(caller)), closeSession, nil
	case mailalert.ArmDocuments:
		library, closeLibrary, err := newDocsService(ctx)
		if err != nil {
			return nil, nil, err
		}
		return boundedLookup(documentArmLookup(library)), closeLibrary, nil
	}
	return nil, nil, fmt.Errorf("unknown arm %q", name)
}

func boundedLookup(lookup mailalert.ArmLookup) mailalert.ArmLookup {
	return func(ctx context.Context, query string, asOf time.Time) (string, error) {
		ctx, cancel := context.WithTimeout(ctx, mailAlertArmTimeout)
		defer cancel()
		return lookup(ctx, query, asOf)
	}
}

// memoryArmLookup recalls what the memory holds about a sender with the arguments the turn preload
// sends (serve_memory_context.go), and renders it as the preload does. The address is quoted:
// memory_recall's schema ranks first a fact or turn carrying a quoted phrase verbatim. as_of, an
// RFC3339 instant in that schema, keeps out facts that were not yet valid when the mail arrived.
func memoryArmLookup(c gofermail.Caller) mailalert.ArmLookup {
	return func(ctx context.Context, address string, asOf time.Time) (string, error) {
		text, err := c.Call(ctx, "memory_recall", map[string]any{
			"mode": "semantic", "query": `"` + address + `"`, "limit": defaultPreloadTopK,
			"as_of": asOf.UTC().Format(time.RFC3339),
		})
		if err != nil {
			return "", err
		}
		var out memoryPreloadResult
		if err := json.Unmarshal([]byte(text), &out); err != nil {
			return "", fmt.Errorf("decode memory recall: %w", err)
		}
		if out.Retrieval.Abstained {
			return "", nil
		}
		keepTurnsBefore(&out, asOf)
		return renderMemoryPreload(out), nil
	}
}

// keepTurnsBefore drops every recalled turn not said strictly before asOf. as_of bounds facts and
// entities on the server, never conversation turns (internal/arcadedb/memory_recall.go), and a
// later turn can be the watch's notice of this very mail or the operator's verdict on it. A turn
// whose time cannot be read is dropped too.
func keepTurnsBefore(out *memoryPreloadResult, asOf time.Time) {
	for _, item := range out.Evidence {
		if item.Conversation == nil {
			continue
		}
		var kept []preloadTurn
		for _, turn := range item.Conversation.Turns {
			if at, ok := turnTime(turn.OccurredAt); ok && at.Before(asOf) {
				kept = append(kept, turn)
			}
		}
		item.Conversation.Turns = kept
	}
}

// turnTime reads a hydrated turn's occurred_at: ArcadeDB's DATETIME string in its default
// `yyyy-MM-dd HH:mm:ss` format, with milliseconds when it has them, in UTC, which is how the
// projector writes it (memory_conversation.go), or RFC3339.
func turnTime(value string) (time.Time, bool) {
	for _, layout := range []string{"2006-01-02 15:04:05.999999999", time.RFC3339Nano} {
		if at, err := time.ParseInLocation(layout, value, time.UTC); err == nil {
			return at, true
		}
	}
	return time.Time{}, false
}

// documentArmLookup is the top passage for a subject, from the retrieval document_search runs,
// scoped to the identity on the context. A document with no passage is skipped: its text is not
// in the answer. A library that is not configured answers gofermail.ErrNotConfigured, so a person
// without one is judged without documents, as without the CRM. Retrieval has no time bound, so
// asOf is not used.
func documentArmLookup(library tools.DocumentLibrary) mailalert.ArmLookup {
	return func(ctx context.Context, subject string, _ time.Time) (string, error) {
		response, err := library.Retrieve(ctx, documents.RetrievalRequest{
			IdentityID: identityctx.IdentityID(ctx), Query: subject, Limit: 1,
		})
		if errors.Is(err, errDocumentLibraryNotConfigured) {
			return "", gofermail.ErrNotConfigured
		}
		if err != nil || response.Abstained {
			return "", err
		}
		for _, document := range response.Documents {
			for _, passage := range document.Passages {
				if text := strings.TrimSpace(passage.Text); text != "" {
					return text, nil
				}
			}
		}
		return "", nil
	}
}
