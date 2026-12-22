import { createContext, type RefObject } from 'react';

export interface ThreadScroll {
  /** The thread's scroll element, once drawn. */
  readonly viewportRef: RefObject<HTMLDivElement | null>;
  /** The thread's history is drawn and no search hit holds the view: a card may place itself. */
  readonly ready: boolean;
}

/** What a card drawn inside the thread needs to bring itself into view without moving a hit. */
export const ThreadScrollContext = createContext<ThreadScroll | undefined>(undefined);
