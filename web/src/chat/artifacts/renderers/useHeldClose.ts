import { useCallback, useMemo, useState } from 'react';
import type { PreviewCloseGuard } from './previewCloseGuardContext';

/** The host half of the close guard: the first close a renderer's unsaved changes meet is held,
 *  the next one goes through. `held` clears when the renderer reports nothing left to lose. */
export function useHeldClose(onClose: () => void): {
  readonly guard: PreviewCloseGuard;
  readonly requestClose: () => void;
  readonly unsaved: boolean;
} {
  const [unsaved, setUnsavedFlag] = useState(false);
  const [held, setHeld] = useState(false);
  const setUnsaved = useCallback((value: boolean) => {
    setUnsavedFlag(value);
    if (!value) setHeld(false);
  }, []);
  const guard = useMemo(() => ({ setUnsaved, held }), [setUnsaved, held]);
  const requestClose = useCallback(() => {
    if (unsaved && !held) {
      setHeld(true);
      return;
    }
    setHeld(false);
    onClose();
  }, [unsaved, held, onClose]);
  return { guard, requestClose, unsaved };
}
