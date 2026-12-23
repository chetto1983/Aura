import { useEffect, useRef, useState } from 'react';

/**
 * The system's close request (Android's Back, Escape) for one open layer. The browser hands it to
 * the last watcher created, so layers close in the order they opened. Without `CloseWatcher` Back
 * keeps navigating: no history entry stands in for it.
 */
export function useCloseRequest(open: boolean, onClose: () => void): void {
  const onCloseRef = useRef(onClose);
  useEffect(() => {
    onCloseRef.current = onClose;
  }, [onClose]);

  // A request spends its watcher, and the layer may stay open (unsent pins, a delete that is
  // still running, a tenant that goes back to its list): a new one is armed after each.
  const [spent, setSpent] = useState(0);
  useEffect(() => {
    if (!open || !('CloseWatcher' in window)) return undefined;
    const watcher = new CloseWatcher();
    watcher.onclose = () => {
      onCloseRef.current();
      setSpent((count) => count + 1);
    };
    return () => {
      watcher.destroy();
    };
  }, [open, spent]);
}
