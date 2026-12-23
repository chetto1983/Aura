import {
  createContext,
  useContext,
  useEffect,
  useRef,
  useState,
  useSyncExternalStore,
} from 'react';

// workOpen — which work lines and rows the person opened. It lives outside the parts that draw
// them: those change place while a run arrives (the runtime adds a reasoning part ahead of a call
// once it has text) and when history redraws the stream. Keys name a turn and a call, never a
// message or a part index; a regenerate, an edit, a branch switch or another thread reuses them,
// so each of those clears the store.

export interface WorkOpenStore {
  readonly isOpen: (key: string) => boolean;
  readonly set: (keys: readonly string[], open: boolean) => void;
  readonly clear: () => void;
  readonly subscribe: (listener: () => void) => () => void;
}

export function createWorkOpenStore(): WorkOpenStore {
  const opened = new Set<string>();
  const listeners = new Set<() => void>();
  const changed = () => {
    for (const listener of listeners) listener();
  };
  return {
    isOpen: (key) => opened.has(key),
    set: (keys, open) => {
      const moved = keys.filter((key) => opened.has(key) !== open);
      if (moved.length === 0) return;
      for (const key of moved) {
        if (open) opened.add(key);
        else opened.delete(key);
      }
      changed();
    },
    clear: () => {
      opened.clear();
      changed();
    },
    subscribe: (listener) => {
      listeners.add(listener);
      return () => {
        listeners.delete(listener);
      };
    },
  };
}

export const WorkOpenContext = createContext<WorkOpenStore | null>(null);

/** The store of one thread, emptied when another one is shown. A new chat taking its id keeps it. */
export function useThreadWorkOpen(threadId: string): WorkOpenStore {
  const [store] = useState(createWorkOpenStore);
  const shown = useRef(threadId);
  useEffect(() => {
    if (shown.current !== '' && shown.current !== threadId) store.clear();
    shown.current = threadId;
  }, [threadId, store]);
  return store;
}

/** The thread's store; a row on its own, as in a test, has one to itself. */
function useStore(): WorkOpenStore {
  const [own] = useState(createWorkOpenStore);
  return useContext(WorkOpenContext) ?? own;
}

/** Whether a row is open, and what a press on it does. */
export function useWorkOpen(key = ''): [boolean, () => void] {
  const store = useStore();
  const open = useSyncExternalStore(store.subscribe, () => store.isOpen(key));
  return [
    open,
    () => {
      store.set([key], !open);
    },
  ];
}

/**
 * Whether the line over some rows is open. It is kept under each of them, so it stays open while
 * any is left: the history takes some reasoning rows away. An opened row with no line over it yet
 * opens the line to come, or the next step would hide what the person is reading.
 */
export function useLineOpen(rowKeys: readonly string[], lined: boolean): [boolean, () => void] {
  const store = useStore();
  const keys = rowKeys.map((key) => `line:${key}`);
  const open = useSyncExternalStore(store.subscribe, () => keys.some(store.isOpen));
  const rowOpen = useSyncExternalStore(store.subscribe, () => rowKeys.some(store.isOpen));
  const wanted = lined ? open : rowOpen;
  useEffect(() => {
    store.set(keys, wanted);
  });
  return [
    open,
    () => {
      store.set(keys, !open);
    },
  ];
}

/** Collapsing with the focus inside what closes returns it to the button that closed it. */
export function collapseKeepingFocus(
  open: boolean,
  bodyId: string,
  trigger: HTMLButtonElement | null,
  toggle: () => void,
): void {
  if (open && document.getElementById(bodyId)?.contains(document.activeElement) === true) {
    trigger?.focus();
  }
  toggle();
}
