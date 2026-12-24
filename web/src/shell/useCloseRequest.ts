import { useEffect, useRef, useState } from 'react';

// Chrome hands Back to the document that has the focus, and a frame has no watcher: the page would
// change under the open layer. The traverse itself still reaches this window.
const layers: (() => void)[] = [];

function keepPageAndCloseTop(event: NavigateEvent) {
  if (event.navigationType !== 'traverse' || !event.cancelable) return;
  // Back only: Forward goes on as before.
  const here = window.navigation.currentEntry;
  if (here === null || event.destination.index >= here.index) return;
  if (!(document.activeElement instanceof HTMLIFrameElement)) return;
  event.preventDefault();
  layers.at(-1)?.();
}

function addLayer(close: () => void): () => void {
  const { navigation } = window;
  if (layers.length === 0) navigation.addEventListener('navigate', keepPageAndCloseTop);
  layers.push(close);
  return () => {
    layers.splice(layers.indexOf(close), 1);
    if (layers.length === 0) navigation.removeEventListener('navigate', keepPageAndCloseTop);
  };
}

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

  // Keyed on `open` alone: arming a new watcher must not move the layer to the top.
  useEffect(() => {
    if (!open || !('CloseWatcher' in window) || !('navigation' in window)) return undefined;
    return addLayer(() => {
      onCloseRef.current();
    });
  }, [open]);

  // A request spends its watcher, and the layer may stay open (unsaved edits, a delete that is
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
