import type { QuietHoursWindow } from './quietHoursApi';

// The last window this browser saw on: the server forgets it when quiet hours are turned off. A
// storage that refuses costs only the memory.

const LAST_KEY = 'aura.quiet-hours.last';
const WINDOW = /^((?:[01]\d|2[0-3]):[0-5]\d)-((?:[01]\d|2[0-3]):[0-5]\d)$/;

/** Null where none is kept, or what is kept is not two different times. */
export function lastWindow(): Required<QuietHoursWindow> | null {
  try {
    const [, start, end] = WINDOW.exec(localStorage.getItem(LAST_KEY) ?? '') ?? [];
    return start === undefined || end === undefined || start === end ? null : { start, end };
  } catch {
    return null;
  }
}

export function keepWindow(start: string, end: string): void {
  try {
    localStorage.setItem(LAST_KEY, `${start}-${end}`);
  } catch {
    // Nothing to do about it.
  }
}
