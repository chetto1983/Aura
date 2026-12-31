import type { AppendMessage, ThreadMessageLike } from '@assistant-ui/react';
import type { ApprovalResolution } from '../approvals/useThreadApprovals';
import type { Asset } from './attachments/types';
import { messageInterruptedReason } from './interruptedRound';

// Pure message/asset-fold helpers for the ExternalStoreChat lane (extracted so the component
// file stays under the 600-LOC cap — refactor-on-touch). NO React, NO runtime coupling: every
// function here maps a message list + assets to a new message list, unit-tested in isolation.

export function appendMessageText(message: AppendMessage): string {
  return message.content
    .filter((p): p is { type: 'text'; text: string } => p.type === 'text')
    .map((p) => p.text)
    .join('');
}

export function userMessage(text: string, attachments: readonly Asset[] = []): ThreadMessageLike {
  return {
    id: crypto.randomUUID(),
    role: 'user',
    content: [{ type: 'text', text }],
    metadata: { custom: { at: Date.now(), ...(attachments.length > 0 ? { attachments } : {}) } },
  };
}

function messageAttachments(message: ThreadMessageLike): readonly Asset[] {
  const metadata = message.metadata?.custom as { attachments?: readonly Asset[] } | undefined;
  return metadata?.attachments ?? [];
}

function withMessageAttachments(
  message: ThreadMessageLike,
  attachments: readonly Asset[],
): ThreadMessageLike {
  const custom = { ...(message.metadata?.custom ?? {}), attachments };
  return { ...message, metadata: { ...message.metadata, custom } };
}

/** The ids a user turn declares it was sent with (migration 0116). */
function declaredAttachmentIDs(message: ThreadMessageLike): readonly string[] {
  const custom = message.metadata?.custom as { attachmentIds?: readonly string[] } | undefined;
  return custom?.attachmentIds ?? [];
}

/**
 * Attach each user turn's assets, by the ids the turn itself declares.
 *
 * An asset carries no message key, so before migration 0116 the only rule was position: the
 * Nth asset went to the Nth user turn, and an image sent with the third message rendered
 * against the first (measured 2026-09-03). A turn now names what it was sent with and gets
 * exactly that; an asset no turn names is placed nowhere. An id with no matching asset is
 * dropped rather than rendered as a placeholder: the asset may have been deleted, and a card
 * for bytes that no longer exist is worse than no card.
 *
 * Agent files never pass through here: the snapshot puts each back on the send_file call that
 * delivered it (migration 0126).
 */
export function attachAssetsToUserMessages(
  messages: readonly ThreadMessageLike[],
  assets: readonly Asset[],
): ThreadMessageLike[] {
  const byID = new Map(assets.map((asset) => [asset.id, asset]));
  return messages.map((message) => {
    const declared = declaredAttachmentIDs(message);
    if (message.role !== 'user' || declared.length === 0) return message;
    const found = declared.flatMap((id) => {
      const asset = byID.get(id);
      if (asset === undefined || asset.status === 'deleted' || asset.status === 'canceled') {
        return [];
      }
      return [asset];
    });
    if (found.length === 0) return message;
    return withMessageAttachments(message, [...messageAttachments(message), ...found]);
  });
}

export function replaceAssetInMessages(
  messages: readonly ThreadMessageLike[],
  asset: Asset,
): ThreadMessageLike[] {
  return messages.map((message) => {
    const attachments = messageAttachments(message);
    if (!attachments.some((item) => item.id === asset.id)) return message;
    return withMessageAttachments(
      message,
      attachments.map((item) => (item.id === asset.id ? asset : item)),
    );
  });
}

/**
 * True when an assistant message carries at least one non-empty TEXT part — a
 * real answer. Messages whose parts are exclusively machinery (tool-call /
 * reasoning / display) must NOT surface the Copy/Regenerate/TTS action bar
 * (operator directive: no message actions on tool cards or reasoning-only
 * turns). Works on both live-built and snapshot-rehydrated messages: the
 * runtime's converted message keeps the same content-part contract.
 */
export function hasAnswerText(message: ThreadMessageLike): boolean {
  if (typeof message.content === 'string') return message.content.trim().length > 0;
  return message.content.some(
    (part) => part.type === 'text' && typeof part.text === 'string' && part.text.trim().length > 0,
  );
}

/** The list with `assistant` in its turn's slot, or appended when the slot is gone. */
export function placeAssistant(
  messages: readonly ThreadMessageLike[],
  index: number,
  assistant: ThreadMessageLike,
): ThreadMessageLike[] {
  const next = messages.slice();
  if (index >= 0 && index < next.length) {
    next[index] = assistant;
  } else {
    next.push(assistant);
  }
  return next;
}

type MessagePart = Exclude<ThreadMessageLike['content'], string>[number];

/** Ended by the person: what it streamed stays. */
const ENDED = { type: 'incomplete', reason: 'cancelled' } as const;
/** Ended at the call it waited for the person about. */
const ENDED_AT_PAUSE = { type: 'incomplete', reason: 'tool-calls' } as const;

/** Where the thread stands: a message sent while a run streams comes after its reply. */
const lastReply = (messages: readonly ThreadMessageLike[]) =>
  messages.findLastIndex((message) => message.role === 'assistant');

const replaceAt = (messages: ThreadMessageLike[], at: number, message: ThreadMessageLike) =>
  messages.map((other, i) => (i === at ? message : other));

/** Stop only detaches the stream, which leaves its message running with no one to end it. */
export function stopRunning(messages: ThreadMessageLike[]): ThreadMessageLike[] {
  const at = lastReply(messages);
  const last = messages[at];
  return last?.status?.type === 'running'
    ? replaceAt(messages, at, { ...last, status: ENDED })
    : messages;
}

/**
 * What the thread shows of an answered pause before the server's history does. A tool approval
 * declined is a refusal (spec 2026-10-12) and marks the call it parked. A cancel ends the thread
 * there, a worker's card included: no run follows to say so, and nothing that waited ran. An
 * accept leaves the list as it is, for the resumed run, and so does a worker's declined call,
 * which is not in the thread.
 *
 * Only the last reply can be paused, so an older call with the same id is never the one meant.
 */
export function settleApproval(
  messages: ThreadMessageLike[],
  { action, approval }: ApprovalResolution,
): ThreadMessageLike[] {
  const at = lastReply(messages);
  const last = messages[at];
  const workers = action === 'decline' && (approval.source ?? '') !== '';
  if (action === 'accept' || workers || last === undefined || typeof last.content === 'string') {
    return messages;
  }
  const settle = (part: MessagePart) => {
    if (part.type !== 'tool-call' || !('awaitingInput' in part) || part.awaitingInput !== true) {
      return part;
    }
    if (action === 'cancel') return { ...part, awaitingInput: false, held: true };
    return part.toolCallId === approval.tool_call_id
      ? { ...part, awaitingInput: false, isError: true, refused: true }
      : part;
  };
  const content = last.content.map(settle);
  const waited =
    last.status?.type === 'requires-action' || content.some((part, i) => part !== last.content[i]);
  if (!waited) return messages;
  const status = action === 'cancel' ? ENDED_AT_PAUSE : last.status;
  return replaceAt(messages, at, { ...last, content, status });
}

/** The thread's tool calls, in the order Aura made them. */
export function toolCallIdsInOrder(messages: readonly ThreadMessageLike[]): readonly string[] {
  return messages.flatMap((message) =>
    typeof message.content === 'string'
      ? []
      : message.content.flatMap((part) =>
          part.type === 'tool-call' && part.toolCallId !== undefined ? [part.toolCallId] : [],
        ),
  );
}

export function assistantErrorMessage(text: string): ThreadMessageLike {
  return {
    id: crypto.randomUUID(),
    role: 'assistant',
    content: [{ type: 'text', text }],
    status: { type: 'incomplete', reason: 'error' },
  };
}

/** The turn a lost connection cut, with its work: a call that began may have acted, and the words
 *  under the turn go by its calls (turnWorked). None when no call had begun. */
export function cutTurn(turn: ThreadMessageLike, text: string): ThreadMessageLike | undefined {
  if (typeof turn.content === 'string') return undefined;
  const acted = turn.content.some(
    (part) =>
      part.type === 'tool-call' &&
      !('refused' in part && part.refused === true) &&
      !('held' in part && part.held === true),
  );
  if (!acted) return undefined;
  const content = [...turn.content, { type: 'text' as const, text }];
  return { ...turn, content, status: { type: 'incomplete', reason: 'error' } };
}

/** Whether the thread's last turn is an assistant turn that ended in an error. */
export function endsInError(messages: readonly ThreadMessageLike[]): boolean {
  const last = messages.at(-1);
  return (
    last?.role === 'assistant' &&
    last.status?.type === 'incomplete' &&
    last.status.reason === 'error'
  );
}

/** Whether the person stopped the thread's last turn, as this tab or the server's history says it. */
export function endsStopped(messages: readonly ThreadMessageLike[]): boolean {
  const last = messages.at(-1);
  if (last?.role !== 'assistant') return false;
  const cut = last.status?.type === 'incomplete' && last.status.reason === ENDED.reason;
  return cut || messageInterruptedReason(last) === 'stopped';
}

/** Whether the thread's last turn is an assistant turn parked on an interrupt (an approval or a
 * question): the stream ended, the run did not finish. */
export function endsParked(messages: readonly ThreadMessageLike[]): boolean {
  const last = messages.at(-1);
  return (
    last?.role === 'assistant' &&
    last.status?.type === 'requires-action' &&
    last.status.reason === 'interrupt'
  );
}

/** A caller-side abort, which is a cancellation rather than a failure: it must never be
 * folded into the transcript as an assistant error turn. */
export const isAbortError = (error: unknown) =>
  error instanceof DOMException && error.name === 'AbortError';

export function isAbortSignalAborted(signal: AbortSignal): boolean {
  return signal.aborted;
}
