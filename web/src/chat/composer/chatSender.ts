// chatSender: how a message reaches the open chat from outside its runtime. The side panel is mounted
// by the shell beside the chat, not inside its AssistantRuntimeProvider, so the open Composer
// registers how it sends, as it does for a file (composerAttach.ts).

/** Sends `text` as a message of its own, what is typed in the composer untouched. False when the
 *  chat takes none now: an answer is awaited there. */
type Send = (text: string) => boolean;

let current: Send | undefined;

/** Registers the open composer's send; the returned close removes it unless a newer one won. */
export function registerChatSender(send: Send): () => void {
  current = send;
  return () => {
    if (current === send) current = undefined;
  };
}

/** Sends `text` in the open chat. False when no chat is open or it takes no message now. */
export function sendToChat(text: string): boolean {
  return current?.(text) ?? false;
}
