import { useEffect, useRef } from 'react';
import { browserRestartDeps, watchRestart } from './restartAura';

interface RestartWatch {
  readonly restarting: boolean;
  /** Asked at the reload: see `watchRestart`. */
  readonly unsaved: boolean;
  readonly onTimeout: () => void;
  /** The page was kept. Without it, nothing is told and the reload is waited for. */
  readonly onStayed: (() => void) | undefined;
}

/** Watches the restart from the moment it is accepted until the page reloads or gives up. */
export function useRestartWatch(watch: RestartWatch) {
  const { restarting } = watch;
  const watched = watch.onStayed !== undefined;
  // A ref, so that what changes on the page meanwhile does not start the watch again.
  const latest = useRef(watch);
  useEffect(() => {
    latest.current = watch;
  });

  useEffect(() => {
    if (!restarting) return undefined;
    return watchRestart(
      browserRestartDeps,
      () => {
        latest.current.onTimeout();
      },
      watched
        ? {
            unsaved: () => latest.current.unsaved,
            onStayed: () => latest.current.onStayed?.(),
          }
        : undefined,
    );
  }, [restarting, watched]);
}
