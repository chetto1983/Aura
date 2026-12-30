import { useCallback, useRef, useState, type ReactNode } from 'react';
import { APPROVALS_PANEL_ATTRIBUTE } from '../chat/useApprovalFocus';
import { ScheduledTaskSheet } from './ScheduledTaskSheet';
import {
  ScheduledTaskSheetContext,
  TASK_OPENER_ATTRIBUTE,
  type OpenedTask,
} from './scheduledTaskSheetContext';

// The sheet is held above the thread and the panel: history draws a card anew when it replaces a
// live run, and the sheet must not close with it.
export function ScheduledTaskSheetProvider({ children }: { readonly children: ReactNode }) {
  const [task, setTask] = useState<OpenedTask | null>(null);
  const opener = useRef<HTMLElement | null>(null);
  /** The activity panel, when one of its rows opened the sheet. */
  const panel = useRef<HTMLElement | null>(null);
  const open = useCallback((next: OpenedTask) => {
    opener.current = document.activeElement instanceof HTMLElement ? document.activeElement : null;
    panel.current = opener.current?.closest(`[${APPROVALS_PANEL_ATTRIBUTE}]`) ?? null;
    setTask(next);
  }, []);
  const close = () => {
    const from = opener.current;
    const id = task?.taskId ?? '';
    setTask(null);
    // After the sheet has let the focus go. A card drawn anew meanwhile has a new button.
    requestAnimationFrame(() => {
      // A deleted or paused task leaves the panel's list, and its row with it.
      const kept = [from, panel.current].find((element) => element?.isConnected);
      const card = `[${TASK_OPENER_ATTRIBUTE}="${CSS.escape(id)}"]`;
      (kept ?? document.querySelector<HTMLElement>(card))?.focus();
    });
  };
  return (
    <ScheduledTaskSheetContext value={open}>
      {children}
      {task === null ? null : <ScheduledTaskSheet key={task.taskId} task={task} onClose={close} />}
    </ScheduledTaskSheetContext>
  );
}
