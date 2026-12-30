import { createContext } from 'react';
import { returnToSender } from './composer/chatSender';

// What a person typed and has not sent, kept in this browser. The page it was typed in does not
// last: another page of the cockpit unmounts the composer, and on a phone a tapped notification
// loads Aura again.

const PREFIX = 'aura.unsent.';
const NEW_CHAT = 'new.';

/** The key of a conversation's text. A chat that has no id yet is one per identity, so that the
 * next person on this browser does not find it. */
export function composerKey(conversationId: string, identityId: string): string {
  return conversationId === '' ? NEW_CHAT + identityId : conversationId;
}

export function readUnsent(key: string): string {
  try {
    return localStorage.getItem(PREFIX + key) ?? '';
  } catch {
    return '';
  }
}

/** Keeps `text` under `key`; an empty text removes the key. */
export function writeUnsent(key: string, text: string): void {
  try {
    if (text === '') localStorage.removeItem(PREFIX + key);
    else localStorage.setItem(PREFIX + key, text);
  } catch {
    // Refused or full: the text lasts as long as the page.
  }
}

interface OpenComposer {
  readonly key: string;
  readonly getText: () => string;
  readonly setText: (text: string) => void;
}

let open: OpenComposer | undefined;

/** The composer on screen, which holds its key's text; the returned close lets go of it. */
export function registerComposer(composer: OpenComposer): () => void {
  open = composer;
  return () => {
    if (open === composer) open = undefined;
  };
}

/** Whether the composer on screen is another chat's. */
export function isAway(key: string): boolean {
  return open !== undefined && open.key !== key;
}

/** Puts back a text that was taken for a send and not sent, ahead of what was typed since. The
 * composer that sent it may be gone by now, or show another conversation. */
export function giveBackUnsent(key: string, text: string): void {
  if (returnToSender(text)) return;
  const composer = open?.key === key ? open : undefined;
  const typed = composer === undefined ? readUnsent(key) : composer.getText();
  const back = [text, typed].filter((part) => part !== '').join('\n\n');
  if (composer === undefined) writeUnsent(key, back);
  else composer.setText(back);
}

/** A new chat got its conversation: what was typed in it goes along. */
export function moveUnsent(from: string, to: string): void {
  writeUnsent(to, readUnsent(from));
  writeUnsent(from, '');
}

/** Removes every kept text, for a sign-out. */
export function forgetUnsent(): void {
  try {
    for (const key of Object.keys(localStorage)) {
      if (key.startsWith(PREFIX)) localStorage.removeItem(key);
    }
  } catch {
    // Storage refused: nothing was kept.
  }
}

/** Where the shell's composer keeps its text; null outside the shell, where nothing is kept. */
export const ComposerDraftKeyContext = createContext<string | null>(null);
