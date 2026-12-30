import type { ReactNode } from 'react';
import { ScheduledTaskSheet } from './ScheduledTaskSheet';
import { ScheduledTaskSheetContext, type OpenedTask } from './scheduledTaskSheetContext';
import { useOpenedSheet } from './useOpenedSheet';

const taskId = (task: OpenedTask) => task.taskId;

// The sheet is held above the thread and the panel: history draws a card anew when it replaces a
// live run, and the sheet must not close with it.
export function ScheduledTaskSheetProvider({ children }: { readonly children: ReactNode }) {
  const [task, open, close] = useOpenedSheet(taskId);
  return (
    <ScheduledTaskSheetContext value={open}>
      {children}
      {task === null ? null : <ScheduledTaskSheet key={task.taskId} task={task} onClose={close} />}
    </ScheduledTaskSheetContext>
  );
}
