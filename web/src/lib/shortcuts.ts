import { useEffect, useLayoutEffect, useRef } from 'react';

/**
 * The keyboard shortcuts (spec A6): one registry of actions, each with its label, its area and its
 * default keys, which the help sheet lists and the hooks bind. Rebinding is left out.
 *
 * A key is written as KeyboardEvent.key names it ("j", "/", "Enter", "ArrowLeft"), and "Mod+" means
 * Ctrl, or ⌘ on a Mac.
 */
export type ShortcutArea = 'global' | 'documents.list' | 'documents.detail';

export interface Shortcut {
  readonly id: string;
  readonly labelKey: string;
  readonly area: ShortcutArea;
  readonly keys: string;
}

export const SHORTCUTS = [
  { id: 'help', labelKey: 'shortcuts.help', area: 'global', keys: '?' },
  { id: 'search', labelKey: 'shortcuts.search', area: 'documents.list', keys: '/' },
  { id: 'next', labelKey: 'shortcuts.nextRow', area: 'documents.list', keys: 'j' },
  { id: 'previous', labelKey: 'shortcuts.previousRow', area: 'documents.list', keys: 'k' },
  { id: 'open', labelKey: 'shortcuts.open', area: 'documents.list', keys: 'Enter' },
  { id: 'upload', labelKey: 'shortcuts.upload', area: 'documents.list', keys: 'u' },
  { id: 'leave', labelKey: 'shortcuts.leaveSelection', area: 'documents.list', keys: 'Escape' },
  {
    id: 'previous',
    labelKey: 'shortcuts.previousDocument',
    area: 'documents.detail',
    keys: 'ArrowLeft',
  },
  { id: 'next', labelKey: 'shortcuts.nextDocument', area: 'documents.detail', keys: 'ArrowRight' },
  { id: 'save', labelKey: 'shortcuts.save', area: 'documents.detail', keys: 'Mod+s' },
  { id: 'back', labelKey: 'shortcuts.back', area: 'documents.detail', keys: 'Escape' },
] as const satisfies readonly Shortcut[];

type Registered = (typeof SHORTCUTS)[number];
export type ShortcutId<A extends ShortcutArea> = Extract<Registered, { area: A }>['id'];

/** The shortcuts the help sheet lists in an area: its own and the global ones. */
export function shortcutsFor(area: ShortcutArea): readonly Shortcut[] {
  return SHORTCUTS.filter((s) => s.area === area || s.area === 'global');
}

function shortcut(area: ShortcutArea, id: string): Shortcut {
  const found = SHORTCUTS.find((s) => s.area === area && s.id === id);
  if (found === undefined) throw new Error(`no shortcut ${area}/${id}`);
  return found;
}

/** aria-keyshortcuts for the control a shortcut presses, in the attribute's own spelling. */
export function ariaKeys(area: ShortcutArea, id: string): string {
  const { keys } = shortcut(area, id);
  if (!keys.startsWith('Mod+')) return keys.length === 1 ? keys.toUpperCase() : keys;
  const key = keys.slice('Mod+'.length).toUpperCase();
  return `Control+${key} Meta+${key}`;
}

/** A field that reads keys for itself, where a plain key is typing, not a command. */
export function isTypingTarget(target: EventTarget | null): boolean {
  return (
    target instanceof Element &&
    target.closest(
      'input, textarea, select, [contenteditable="true"], [role="combobox"], [role="listbox"]',
    ) !== null
  );
}

/** A box that the arrows scroll while it holds the focus, as a zoomed page. */
function scrollsWithArrows(target: EventTarget | null): boolean {
  return target instanceof Element && target.closest('[data-arrows-scroll]') !== null;
}

interface KeyPress {
  readonly key: string;
  readonly ctrlKey: boolean;
  readonly metaKey: boolean;
  readonly altKey: boolean;
  readonly shiftKey: boolean;
  readonly target: EventTarget | null;
}

/** Whether event presses keys. A plain key never counts inside a field; a Mod combination, which
 * types nothing, does, so a field being edited can be saved. "?" is Shift on most layouts, so its
 * Shift is not read. */
export function pressed(keys: string, event: KeyPress): boolean {
  if (event.altKey) return false;
  if (keys.startsWith('Mod+')) {
    return (
      (event.ctrlKey || event.metaKey) &&
      event.key.toLowerCase() === keys.slice('Mod+'.length).toLowerCase()
    );
  }
  if (event.ctrlKey || event.metaKey || isTypingTarget(event.target)) return false;
  if (keys.startsWith('Arrow') && scrollsWithArrows(event.target)) return false;
  if (keys === '?') return event.key === '?';
  return !event.shiftKey && event.key.toLowerCase() === keys.toLowerCase();
}

/** A dialog is open: its keys are its own (Escape closes it, not the page under it). */
function dialogOpen(): boolean {
  return document.querySelector('[role="dialog"], [role="alertdialog"]') !== null;
}

/** useShortcuts binds an area's shortcuts to handlers while the calling component is mounted. */
export function useShortcuts<A extends ShortcutArea>(
  area: A,
  handlers: Partial<Record<ShortcutId<A>, () => void>>,
): void {
  const current = useRef<Partial<Record<string, () => void>>>(handlers);
  useLayoutEffect(() => {
    current.current = handlers;
  });
  useEffect(() => {
    const onKey = (event: KeyboardEvent) => {
      if (event.defaultPrevented || dialogOpen()) return;
      const hit = SHORTCUTS.find(
        (s) => s.area === area && current.current[s.id] !== undefined && pressed(s.keys, event),
      );
      if (hit === undefined) return;
      event.preventDefault();
      current.current[hit.id]?.();
    };
    window.addEventListener('keydown', onKey);
    return () => {
      window.removeEventListener('keydown', onKey);
    };
  }, [area]);
}
