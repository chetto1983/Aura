import { createContext, useContext } from 'react';
import type { DisplayScheduledTask } from '../chat/displays/types';
import type { SchedulerTask } from '../governance/schedulerApi';

/** What a card or a panel's row knows of a task: enough to name it once it is gone. */
export type OpenedTask = DisplayScheduledTask & {
  /** The panel's row of a task the list route does not hold. */
  readonly row?: SchedulerTask;
};

/** The attribute of a control that opens a task's sheet; its value is the task. */
export const TASK_OPENER_ATTRIBUTE = 'data-task-opener';

export const ScheduledTaskSheetContext = createContext<(task: OpenedTask) => void>(() => undefined);

export function useOpenScheduledTask(): (task: OpenedTask) => void {
  return useContext(ScheduledTaskSheetContext);
}
