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
  readonly toggle: (key: string) => void;
  readonly clear: () => void;
  readonly subscribe: (listener: () => void) => () => void;
}

export function createWorkOpenStore(): WorkOpenStore {
  const open = new Set<string>();
  const listeners = new Set<() => void>();
  const changed = () => {
    for (const listener of listeners) listener();
  };
  return {
    isOpen: (key) => open.has(key),
    toggle: (key) => {
      if (!open.delete(key)) open.add(key);
      changed();
    },
    clear: () => {
      open.clear();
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

const noSubscription = () => () => undefined;

/** Open state by key from the thread's store; without one, or without a key, it is local. */
export function useWorkOpen(key: string | undefined): [boolean, () => void] {
  const store = useContext(WorkOpenContext);
  const [local, setLocal] = useState(false);
  const stored = useSyncExternalStore(
    store?.subscribe ?? noSubscription,
    () => key !== undefined && store?.isOpen(key) === true,
  );
  if (store !== null && key !== undefined) {
    return [
      stored,
      () => {
        store.toggle(key);
      },
    ];
  }
  return [
    local,
    () => {
      setLocal((value) => !value);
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
