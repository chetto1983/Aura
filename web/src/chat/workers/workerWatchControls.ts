import { createContext, useContext } from 'react';
import type { DisplayChildReport } from '../displays/types';
import type { SwarmStatus } from '../displays/swarmRow';
import type { CoordinatorRunStatus, WorkerStatus } from './workerStream';

export interface WorkerWatchController {
  readonly workers: readonly DisplayChildReport[];
  readonly statuses: ReadonlyMap<string, WorkerStatus>;
  readonly coordinator?: CoordinatorRunStatus;
  readonly registerWorkers: (
    registrationId: string,
    workers: readonly DisplayChildReport[],
  ) => () => void;
  readonly watchWorker: (childId: string, workers?: readonly DisplayChildReport[]) => void;
  readonly viewReport: () => void;
}

const NOOP_CONTROLLER: WorkerWatchController = {
  workers: [],
  statuses: new Map(),
  registerWorkers: () => () => undefined,
  watchWorker: () => undefined,
  viewReport: () => undefined,
};

export const WorkerWatchContext = createContext<WorkerWatchController | null>(null);

export function useWatchWorker(): WorkerWatchController {
  return useContext(WorkerWatchContext) ?? NOOP_CONTROLLER;
}

/** A worker's status as the live stream last reported it, or its report's when none has. */
export function liveWorkerStatus(
  worker: DisplayChildReport,
  statuses: ReadonlyMap<string, WorkerStatus>,
): SwarmStatus {
  return statuses.get(worker.child_id)?.status ?? worker.status;
}

/** The workers still at it: running, waiting for an answer, or stalled. */
export function activeWorkers(
  workers: readonly DisplayChildReport[],
  statuses: ReadonlyMap<string, WorkerStatus>,
): readonly DisplayChildReport[] {
  return workers.filter((worker) =>
    ['running', 'needs_user_input', 'stalled'].includes(liveWorkerStatus(worker, statuses)),
  );
}
