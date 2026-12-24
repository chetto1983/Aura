import { useAui, useAuiState } from '@assistant-ui/react';
import { useContext, useEffect, useLayoutEffect, useRef } from 'react';
import { ComposerDraftKeyContext, readUnsent, registerComposer, writeUnsent } from './unsentText';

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
    if (shown.current === draftKey) return;
    shown.current = draftKey;
    const kept = readUnsent(draftKey);
    if (kept !== aui.composer.getState().text) aui.composer.setText(kept);
  }, [aui, draftKey]);

  useLayoutEffect(
    () =>
      registerComposer({
        key: draftKey,
        getText: () => aui.composer.getState().text,
        setText: (next) => {
          aui.composer.setText(next);
        },
      }),
    [aui, draftKey],
  );

  // The composer's text now, not this render's: the effect above may just have changed it.
  useEffect(() => {
    writeUnsent(draftKey, aui.composer.getState().text);
  }, [aui, draftKey, text]);

  return null;
}
