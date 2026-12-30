import { useEffect, useState } from 'react';
import type { SchedulerRun } from '../governance/schedulerApi';

// "Esegui ora" only moves the task's next fire to now: the scheduler's tick starts the run later.
// Until that run shows the button says so and takes no second press, which would run it twice.

/** The longest the button waits: a tick comes well within it. */
const WAIT_MS = 45_000;

/** `runs` are the newest first; `end` is for a refused press, after which nothing will run. */
export function useStarting(runs: readonly SchedulerRun[] | undefined) {
  // The newest run at the press: '' for none, undefined when the runs could not be read.
  const [asked, setAsked] = useState<{ readonly newest: string | undefined } | null>(null);
  const shown =
    asked !== null &&
    (asked.newest === undefined
      ? runs?.[0]?.Status === 'running'
      : (runs?.[0]?.ID ?? '') !== asked.newest);

  useEffect(() => {
    if (asked === null) return undefined;
    const timer = setTimeout(() => {
      setAsked(null);
    }, WAIT_MS);
    return () => {
      clearTimeout(timer);
    };
  }, [asked]);

  return {
    on: asked !== null && !shown,
    begin: () => {
      setAsked({ newest: runs === undefined ? undefined : (runs[0]?.ID ?? '') });
    },
    end: () => {
      setAsked(null);
    },
  };
}
