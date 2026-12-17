package main

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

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
		caller, closeSession, err := openMountCaller(memoryServerName)(ctx)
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
func memoryArmLookup(c mailalert.Caller) mailalert.ArmLookup {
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
		return renderMemoryPreload(out), nil
	}
}

// documentArmLookup is the top passage for a subject, from the retrieval document_search runs,
// scoped to the identity on the context. A document with no passage is skipped: its text is not
// in the answer. Retrieval has no time bound, so asOf is not used.
func documentArmLookup(library tools.DocumentLibrary) mailalert.ArmLookup {
	return func(ctx context.Context, subject string, _ time.Time) (string, error) {
		response, err := library.Retrieve(ctx, documents.RetrievalRequest{
			IdentityID: identityctx.IdentityID(ctx), Query: subject, Limit: 1,
		})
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
