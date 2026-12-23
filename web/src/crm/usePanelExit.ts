import { useCallback, useRef, useState } from 'react';
import { useWideView } from '@/documents/useWideView';
import { useCloseRequest } from '@/shell/useCloseRequest';

/**
 * The ways out of the record panel. On a phone it covers the list: the system's Back takes the
 * innermost step, `back`, and a form with a change in it, on a new record or an existing one, is
 * dropped only after a question, whatever dropped it. Beside the list neither happens.
 */
export function usePanelExit(back: () => void) {
  const covers = !useWideView();
  // Read only when a way out is taken, so typing renders nothing here.
  const typed = useRef(false);
  const onTyped = useCallback((next: boolean) => {
    typed.current = next;
  }, []);
  const [asked, setAsked] = useState<(() => void) | null>(null);
  function leave(step: () => void) {
    if (covers && typed.current) setAsked(() => step);
    else step();
  }
  // Disarmed while asking: the dialog's own watcher is then the only one, and Back keeps writing.
  useCloseRequest(covers && asked === null, () => {
    leave(back);
  });
  return {
    onTyped,
    leave,
    asking: asked !== null,
    keep: () => {
      setAsked(null);
    },
    discard: () => {
      setAsked(null);
      asked?.();
    },
  };
}
