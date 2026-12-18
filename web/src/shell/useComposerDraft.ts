import { useCallback, useRef, useState } from 'react';
import type { ComposerDraftPrompt } from '../chat/Composer';

/** The text other surfaces put in the composer. `keepTyped` puts it ahead of what is typed there,
 *  and ahead of a draft still waiting for the composer (locked by an approval), which it keeps the
 *  same way. */
export function useComposerDraft(showChat: () => void) {
  const [draftPrompt, setDraftPrompt] = useState<ComposerDraftPrompt | undefined>(undefined);
  const nonce = useRef(0);

  const requestComposerDraft = useCallback(
    (text: string, keepTyped = false) => {
      nonce.current += 1;
      const next = nonce.current;
      setDraftPrompt((pending) => ({
        text: keepTyped && pending !== undefined ? `${text}\n\n${pending.text}` : text,
        nonce: next,
        keepTyped,
      }));
      showChat();
    },
    [showChat],
  );

  const consumeComposerDraft = useCallback((consumed: number) => {
    setDraftPrompt((current) => (current?.nonce === consumed ? undefined : current));
  }, []);

  return { draftPrompt, requestComposerDraft, consumeComposerDraft };
}
