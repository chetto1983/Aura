package main

import (
	"github.com/chetto1983/aura/internal/assets"
	"github.com/chetto1983/aura/internal/cron/handlers"
)

// buildDocumentTrashSweep gives the nightly retention job the pass that purges every identity's
// trashed documents whose purge time has come (spec A4). It returns a bare nil, which the
// retention handler skips, when serve has no file browser or no trash: `aura chat`, or a
// deployment without ArcadeDB, where a delete is final.
func buildDocumentTrashSweep(chat *chatEnv) handlers.Sweeper {
	if chat.fileBrowser == nil || chat.fileBrowser.Trash == nil || chat.identity == nil {
		return nil
	}
	return assets.TrashSweep{Browser: chat.fileBrowser, Identities: identityRoster{store: chat.identity}}
}
