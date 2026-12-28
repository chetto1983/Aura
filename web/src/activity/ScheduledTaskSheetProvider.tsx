import { useCallback, useRef, useState, type ReactNode } from 'react';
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
  const open = useCallback((next: OpenedTask) => {
    opener.current = document.activeElement instanceof HTMLElement ? document.activeElement : null;
    setTask(next);
  }, []);
  const close = () => {
    const from = opener.current;
    const id = task?.taskId ?? '';
    setTask(null);
    // After the sheet has let the focus go. A card drawn anew meanwhile has a new button.
    requestAnimationFrame(() => {
      const target = from?.isConnected
        ? from
        : document.querySelector<HTMLElement>(`[${TASK_OPENER_ATTRIBUTE}="${CSS.escape(id)}"]`);
      target?.focus();
    });
  };
  return (
    <ScheduledTaskSheetContext value={open}>
      {children}
      {task === null ? null : <ScheduledTaskSheet key={task.taskId} task={task} onClose={close} />}
    </ScheduledTaskSheetContext>
  );
}
