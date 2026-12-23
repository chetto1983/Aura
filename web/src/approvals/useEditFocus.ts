import { useCallback, useEffect, useRef, type RefObject } from 'react';

interface EditFocus {
  /** What holds the fields. */
  readonly panel: RefObject<HTMLDivElement | null>;
  readonly pencil: RefObject<HTMLButtonElement | null>;
  /** The fields are about to open or close by a press here, and the focus follows. */
  readonly moves: () => void;
}

/** Moves the focus to the first field once a message's fields open, and back to the pencil once
 *  they close. Fields that open or close from another place showing the same card move nothing. */
export function useEditFocus(writing: boolean): EditFocus {
  const panel = useRef<HTMLDivElement>(null);
  const pencil = useRef<HTMLButtonElement>(null);
  const moving = useRef(false);
  const moves = useCallback(() => {
    moving.current = true;
  }, []);
  useEffect(() => {
    if (!moving.current) return;
    moving.current = false;
    // What had it is gone with the change. A person who went elsewhere during a slow read stays
    // there.
    if (document.activeElement !== document.body) return;
    const first = panel.current?.querySelector<HTMLElement>('input, textarea');
    (writing ? first : pencil.current)?.focus();
  }, [writing]);
  return { panel, pencil, moves };
}
