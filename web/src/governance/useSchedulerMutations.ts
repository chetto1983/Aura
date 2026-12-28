import { useMutation, useQueryClient } from '@tanstack/react-query';
import { ACTIVITY_KEY } from '../activity/activityApi';
import {
  cancelSchedulerTask,
  editSchedulerTask,
  pauseSchedulerTask,
  resumeSchedulerTask,
  runSchedulerTask,
  type SchedulerEditRequest,
} from './schedulerApi';

// useSchedulerMutations holds the GOV-03 write hooks (run / pause / resume / cancel / edit), for
// the board and for a task's sheet. Each is a single fetch mutationFn that THROWS
// `Error("HTTP <n>")` on a non-200. However it ends, what is read of the tasks is read again, and
// the mutation stays pending until it is, so a control never shows the old state in between. With
// no network it fails at once, instead of waiting to be sent later.

export const SCHEDULER_QUERY_KEY = ['governance', 'scheduler', 'tasks'] as const;
/** Every read of the tasks, their runs included. */
const SCHEDULER_READS = ['governance', 'scheduler'] as const;

function useSchedulerMutation<T>(mutationFn: (input: T) => Promise<void>) {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn,
    networkMode: 'always',
    onSettled: () =>
      Promise.all(
        [SCHEDULER_READS, [ACTIVITY_KEY]].map((queryKey) =>
          queryClient.invalidateQueries({ queryKey }),
        ),
      ),
  });
}

export function useRunTask() {
  return useSchedulerMutation(runSchedulerTask);
}

export function usePauseTask() {
  return useSchedulerMutation(pauseSchedulerTask);
}

export function useResumeTask() {
  return useSchedulerMutation(resumeSchedulerTask);
}

export function useCancelTask() {
  return useSchedulerMutation(cancelSchedulerTask);
}

export function useEditTask() {
  return useSchedulerMutation(({ id, req }: { id: string; req: SchedulerEditRequest }) =>
    editSchedulerTask(id, req),
  );
}
