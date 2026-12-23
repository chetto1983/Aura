import { vi } from 'vitest';

// jsdom has no CloseWatcher. This one keeps the browser's two rules the cockpit relies on: a
// request goes to the last watcher created, and it spends that watcher.
let watchers: StubWatcher[] = [];

class StubWatcher {
  onclose: (() => void) | null = null;
  constructor() {
    watchers.push(this);
  }
  destroy() {
    watchers = watchers.filter((watcher) => watcher !== this);
  }
}

export function stubCloseWatcher(): void {
  watchers = [];
  vi.stubGlobal('CloseWatcher', StubWatcher);
}

export function liveWatchers(): readonly StubWatcher[] {
  return watchers;
}

/** The system's Back: it reaches the top layer only. */
export function closeRequest(): void {
  const top = watchers.at(-1);
  if (top === undefined) return;
  top.destroy();
  top.onclose?.();
}
