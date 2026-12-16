import { createContext, useContext } from 'react';
import type { RendererProps } from '../chat/artifacts/renderers/PreviewStatus';

/** What the chat needs of the slot beside it: a card opens or announces its tenant in the panel. */
export interface SidePanelSlot {
  readonly shownSession: string | null;
  readonly openBrowser: (session: string) => void;
  readonly autoOpenBrowser: (session: string, onceKey: string) => void;
  readonly shownArtifactId: string | null;
  readonly openArtifact: (artifact: RendererProps, from: 'chat' | 'list') => void;
}

export const SidePanelContext = createContext<SidePanelSlot | null>(null);

/** Null outside the shell: the browser card then links to the full page, an artifact opens a dialog. */
export function useSidePanelSlot(): SidePanelSlot | null {
  return useContext(SidePanelContext);
}
