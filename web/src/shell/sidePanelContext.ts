import { createContext, useContext } from 'react';
import type { RendererProps } from '../chat/artifacts/renderers/PreviewStatus';

/** What the chat needs of the slot beside it: a card opens or announces its tenant in the panel. */
export interface SidePanelSlot {
  readonly shownSession: string | null;
  readonly openBrowser: (session: string) => void;
  readonly autoOpenBrowser: (session: string, onceKey: string) => void;
  readonly openArtifact: (artifact: RendererProps, from: 'chat' | 'list') => void;
  /** Puts text in the composer ahead of what is typed there; on a phone it also closes the drawer
   *  that covers the composer. */
  readonly draftToComposer: (text: string) => void;
}

export const SidePanelContext = createContext<SidePanelSlot | null>(null);

/** Null outside the shell: the browser card then links to the full page, an artifact opens a dialog. */
export function useSidePanelSlot(): SidePanelSlot | null {
  return useContext(SidePanelContext);
}
