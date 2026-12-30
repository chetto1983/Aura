import { useCallback, useRef, useState } from 'react';
import { APPROVALS_PANEL_ATTRIBUTE } from '../chat/useApprovalFocus';
import { TASK_OPENER_ATTRIBUTE } from './scheduledTaskSheetContext';

/** What a sheet shows, and where the focus goes back to when it closes. */
export function useOpenedSheet<T>(idOf: (item: T) => string) {
  const [item, setItem] = useState<T | null>(null);
  const opener = useRef<HTMLElement | null>(null);
  /** The activity panel, when one of its rows opened the sheet. */
  const panel = useRef<HTMLElement | null>(null);
  const open = useCallback((next: T) => {
    opener.current = document.activeElement instanceof HTMLElement ? document.activeElement : null;
    panel.current = opener.current?.closest(`[${APPROVALS_PANEL_ATTRIBUTE}]`) ?? null;
    setItem(next);
  }, []);
  const close = () => {
    const from = opener.current;
    const id = item === null ? '' : idOf(item);
    setItem(null);
    // After the sheet has let the focus go. A card drawn anew meanwhile has a new button.
    requestAnimationFrame(() => {
      // A deleted or paused task leaves the panel's list, and its row with it.
      const kept = [from, panel.current].find((element) => element?.isConnected);
      const card = `[${TASK_OPENER_ATTRIBUTE}="${CSS.escape(id)}"]`;
      (kept ?? document.querySelector<HTMLElement>(card))?.focus();
    });
  };
  return [item, open, close] as const;
}
