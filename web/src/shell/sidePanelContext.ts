import { createContext, useContext } from 'react';

/** What the chat needs of the slot beside it: the browser card opens or announces the panel. */
export interface SidePanelBrowser {
  readonly shownSession: string | null;
  readonly openBrowser: (session: string) => void;
  readonly autoOpenBrowser: (session: string, onceKey: string) => void;
}

export const SidePanelContext = createContext<SidePanelBrowser | null>(null);

/** Null outside the shell: the card then links to the full page instead. */
export function useSidePanelBrowser(): SidePanelBrowser | null {
  return useContext(SidePanelContext);
}
