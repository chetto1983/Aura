import { createContext, useContext } from 'react';
import type { RendererProps } from '../chat/artifacts/renderers/PreviewStatus';

/** What the chat needs of the slot beside it: a card opens or announces its tenant in the panel. */
export interface SidePanelSlot {
  readonly shownSession: string | null;
  readonly openBrowser: (session: string) => void;
  readonly autoOpenBrowser: (session: string, onceKey: string) => void;
  readonly openArtifact: (artifact: RendererProps, from: 'chat' | 'list') => void;
  /** Sends text as a message of the chat; on a phone it also closes the drawer that covers it.
   *  False when the chat takes none now: nothing was sent. `undelivered` runs if it took the text
   *  and the text then did not reach Aura. */
  readonly sendToChat: (text: string, undelivered: () => void) => boolean;
  /** The session whose page this window's view has in the person's hands, as the server said last. */
  readonly drivenSession: string | null;
  /** Grows when a view lets a page go: a picture of it taken before is of another moment. */
  readonly browserFreed: number;
  /** The last page a person gave back in this conversation; `seq` tells one time from another. */
  readonly handedBack: { readonly session: string; readonly seq: number } | null;
  /** The view of `session` has its page in the person's hands, or no longer has. */
  readonly browserDriven: (session: string, driving: boolean) => void;
  /** The view of `session` closed and the server has the page. */
  readonly browserLeft: (session: string) => void;
  /** The person gave the page back for Aura to go on, and the server has it. */
  readonly handBack: (session: string) => void;
  /** The artifact list says a preview is open over it, which may hold unsaved work. */
  readonly holdPreview?: (open: boolean) => void;
  /** What a sheet of the chat's was opened over: it changes with the conversation, with the panel
   *  opening over it and with a tapped notification. */
  readonly coverKey?: string;
}

export const SidePanelContext = createContext<SidePanelSlot | null>(null);

/** Null outside the shell: the browser card then links to the full page, an artifact opens a dialog. */
export function useSidePanelSlot(): SidePanelSlot | null {
  return useContext(SidePanelContext);
}
