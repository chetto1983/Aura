import { useAui, useAuiState } from '@assistant-ui/react';
import { useContext, useEffect, useLayoutEffect, useRef } from 'react';
import { ComposerDraftKeyContext, isNewChatKey, readUnsent, writeUnsent } from './unsentText';

/** Keeps the composer's unsent text with its conversation, and puts it back. */
export function DraftKeeper() {
  const draftKey = useContext(ComposerDraftKeyContext);
  return draftKey === null ? null : <KeptDraft draftKey={draftKey} />;
}

function KeptDraft({ draftKey }: { readonly draftKey: string }) {
  const aui = useAui();
  const text = useAuiState((s) => s.composer.text);
  /** The key the composer's text belongs to: one composer serves every conversation. */
  const shown = useRef<string | null>(null);

  // A layout effect: a text prepared for this conversation is applied in an effect of the composer,
  // and must find the kept one there.
  useLayoutEffect(() => {
    const before = shown.current;
    if (before === draftKey) return;
    shown.current = draftKey;
    const typed = aui.composer.getState().text;
    const kept = readUnsent(draftKey);
    // A new chat gets its id while its first message leaves: what was typed since is its own.
    const sameChat =
      before !== null && isNewChatKey(before) && aui.thread.getState().isRunning && kept === '';
    if (sameChat) writeUnsent(before, '');
    else if (kept !== typed) aui.composer.setText(kept);
  }, [aui, draftKey]);

  // The composer's text now, not this render's: the effect above may just have changed it.
  useEffect(() => {
    writeUnsent(draftKey, aui.composer.getState().text);
  }, [aui, draftKey, text]);

  return null;
}
