import { createContext, type RefObject } from 'react';

export interface ThreadScroll {
  /** The thread's scroll element, once drawn. */
  readonly viewportRef: RefObject<HTMLDivElement | null>;
  /** The view is held on a search hit: nothing else may move it. */
  readonly holding: boolean;
}

/** What a card drawn inside the thread needs to bring itself into view without moving a hit. */
export const ThreadScrollContext = createContext<ThreadScroll | undefined>(undefined);
