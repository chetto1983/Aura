import { useCallback, useRef, useState } from 'react';
import type { ComposerDraftPrompt } from '../chat/Composer';

function merged(
  pending: ComposerDraftPrompt | undefined,
  text: string,
  keepTyped: boolean,
): Omit<ComposerDraftPrompt, 'nonce'> {
  if (keepTyped && pending !== undefined) return { text: `${text}\n\n${pending.text}`, keepTyped };
  if (pending?.keepTyped === true) return { text: `${pending.text}\n\n${text}`, keepTyped: true };
  return { text, keepTyped };
}

/** The text other surfaces put in the composer. `keepTyped` puts it ahead of what is typed there,
 *  and ahead of a draft still waiting for the composer (locked by an approval), which it keeps the
 *  same way. A plain draft replaces what is typed, but never a waiting `keepTyped` one: it goes
 *  after it, and what is typed is kept. */
export function useComposerDraft(onRequest: () => void) {
  const [draftPrompt, setDraftPrompt] = useState<ComposerDraftPrompt | undefined>(undefined);
  const nonce = useRef(0);

  const requestComposerDraft = useCallback(
    (text: string, keepTyped = false) => {
      nonce.current += 1;
      const next = nonce.current;
      setDraftPrompt((pending) => ({ ...merged(pending, text, keepTyped), nonce: next }));
      onRequest();
    },
    [onRequest],
  );

  const consumeComposerDraft = useCallback((consumed: number) => {
    setDraftPrompt((current) => (current?.nonce === consumed ? undefined : current));
  }, []);

  return { draftPrompt, requestComposerDraft, consumeComposerDraft };
}
