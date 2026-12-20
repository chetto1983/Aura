import { useSyncExternalStore } from 'react';

export const ANIMATE_STORAGE_KEY = 'aura.animate';

const listeners = new Set<() => void>();
// What this tab follows when storage is unavailable.
let unstored = true;

export function getAnimate(): boolean {
  try {
    return localStorage.getItem(ANIMATE_STORAGE_KEY) !== 'off';
  } catch {
    return unstored;
  }
}

export function setAnimate(on: boolean): void {
  const changed = getAnimate() !== on;
  unstored = on;
  try {
    localStorage.setItem(ANIMATE_STORAGE_KEY, on ? 'on' : 'off');
  } catch {
    /* storage unavailable: `unstored` carries the choice until the tab reloads */
  }
  if (!changed) return;
  for (const listener of listeners) listener();
}

function subscribe(listener: () => void): () => void {
  listeners.add(listener);
  window.addEventListener('storage', listener);
  return () => {
    listeners.delete(listener);
    window.removeEventListener('storage', listener);
  };
}

/** Whether Aura's animations play in the chat: on until the operator turns them off. */
export function useAnimateAura(): boolean {
  return useSyncExternalStore(subscribe, getAnimate);
}
