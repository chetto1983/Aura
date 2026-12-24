// chatSender: how a message reaches the open chat from outside its runtime. The side panel is mounted
// by the shell beside the chat, not inside its AssistantRuntimeProvider, so the open Composer
// registers how it sends, as it does for a file (composerAttach.ts).

/** Sends `text` as a message of its own, what is typed in the composer untouched. False when the
 *  chat takes none now: an answer is awaited there. */
type Send = (text: string) => boolean;

let current: Send | undefined;
/** The last text sent from out here, and what to do if it does not get there. */
let last: { readonly text: string; readonly undelivered: () => void } | undefined;

/** Registers the open composer's send; the returned close removes it unless a newer one won. */
export function registerChatSender(send: Send): () => void {
  current = send;
  return () => {
    if (current === send) current = undefined;
  };
}

/** Sends `text` in the open chat. False when no chat is open or it takes no message now.
 *  `undelivered` runs if the chat took it and it then did not reach Aura. */
export function sendToChat(text: string, undelivered: () => void): boolean {
  if (current?.(text) !== true) return false;
  last = { text: text.trim(), undelivered };
  return true;
}

/** A text the chat could not deliver, back to where it was written. False for one typed in the
 *  composer, which goes back there. */
export function returnToSender(text: string): boolean {
  if (last?.text !== text.trim()) return false;
  last.undelivered();
  // Asked again for the same text (a composer that remounts), it has nothing more to give back.
  last = { text: last.text, undelivered: () => undefined };
  return true;
}
