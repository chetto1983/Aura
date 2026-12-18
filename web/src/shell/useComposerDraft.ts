import { useCallback, useRef, useState } from 'react';
import type { ComposerDraftPrompt } from '../chat/Composer';

/** The text other surfaces put in the composer. `keepTyped` puts it ahead of what is typed there. */
export function useComposerDraft(showChat: () => void) {
  const [draftPrompt, setDraftPrompt] = useState<ComposerDraftPrompt | undefined>(undefined);
  const nonce = useRef(0);

  const requestComposerDraft = useCallback(
    (text: string, keepTyped = false) => {
      nonce.current += 1;
      setDraftPrompt({ text, nonce: nonce.current, keepTyped });
      showChat();
    },
    [showChat],
  );

  const consumeComposerDraft = useCallback((consumed: number) => {
    setDraftPrompt((current) => (current?.nonce === consumed ? undefined : current));
  }, []);

  return { draftPrompt, requestComposerDraft, consumeComposerDraft };
}
