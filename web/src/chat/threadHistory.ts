import type { ThreadMessageLike } from '@assistant-ui/react';
import { listThreadAssets } from './attachments/api';
import type { Asset } from './attachments/types';
import { attachAssetsToUserMessages } from './ExternalStoreChat_folds';
import { mapTreeMessages } from './ExternalStoreChat_tree';
import { backendSeqOf, lastSeqOf } from './messageSeq';
import {
  fetchThreadPart,
  treeHeadPath,
  type ThreadPart,
  type ThreadTree,
} from './sseAdapter_snapshot';

// threadHistory — what the chat on screen reads of its history. The main chat never ends, so its end
// is read, and grows upwards; any other chat is read whole. Every read after the first asks for all
// the end holds, so whoever refreshes the chat need not know which kind it is. A stretch of the main
// chat that does not reach its end is read apart from it (useHistoryParts).

const PART_TURNS = 60;
/** How many parts the end may hold before the person's return to the last message lets go of them. */
const PARTS_HELD = 3;
/** How many turns are read ahead of the one a search hit names. */
const TURNS_AHEAD = 10;

/** Whether a thread is the main chat; the list says so, and may not have answered yet. */
export type MainChat = boolean | 'unknown';

/** The open chat, and how much of a main one its end holds. */
interface ShownPart {
  readonly threadId: string;
  readonly mainChat: MainChat;
  /** Undefined until a first part is read, and in a chat read whole. */
  readonly firstSeq: number | undefined;
  readonly earlier: boolean;
}

let shown: ShownPart = { threadId: '', mainChat: false, firstSeq: undefined, earlier: false };
const watchers = new Set<() => void>();

export const shownPart = () => shown;

export function watchShownPart(onChange: () => void): () => void {
  watchers.add(onChange);
  return () => watchers.delete(onChange);
}

function show(part: ShownPart) {
  shown = part;
  watchers.forEach((tell) => {
    tell();
  });
}

/** Names the open chat, before anything reads it. */
export function openHistory(threadId: string, mainChat: MainChat): void {
  show({ threadId, mainChat, firstSeq: undefined, earlier: false });
}

/** Resolves once it is known whether the open chat is the main one, and rejects when it is left. */
function whenKnown(signal?: AbortSignal): Promise<void> {
  const { threadId } = shown;
  return new Promise((resolve, reject) => {
    const leave = () => {
      stop();
      reject(new DOMException('The history is not wanted any more.', 'AbortError'));
    };
    const unwatch = watchShownPart(() => {
      if (shown.threadId !== threadId) {
        leave();
        return;
      }
      if (shown.mainChat === 'unknown') return;
      stop();
      resolve();
    });
    const stop = () => {
      unwatch();
      signal?.removeEventListener('abort', leave);
    };
    signal?.addEventListener('abort', leave);
  });
}

/**
 * The persisted turns as the chat shows them. The snapshot names a user turn's files
 * by id only (migration 0116), so every path that puts the server's history on screen goes
 * through here; one that skipped it dropped the card of a photo sent earlier, until a reload
 * (measured 2026-10-27). A failed asset listing leaves the turns without cards rather than
 * failing the whole history; an abort still aborts.
 */
async function readPart(threadId: string, part: string, signal?: AbortSignal): Promise<ThreadPart> {
  const tree = await fetchThreadPart(threadId, part, signal);
  let assets: Asset[] = [];
  try {
    assets = await listThreadAssets(threadId, signal);
  } catch (err) {
    if (err instanceof DOMException && err.name === 'AbortError') throw err;
  }
  signal?.throwIfAborted();
  return mapTreeMessages(tree, (all) => attachAssetsToUserMessages(all, assets));
}

/** Every turn after the one stored before it: the main chat has no branch. */
function inOneLine(part: ThreadPart): ThreadPart {
  const ids = part.items.map(({ message }) => message.id ?? null);
  return {
    ...part,
    items: part.items.map((item, i) => ({ ...item, parentId: ids[i - 1] ?? null })),
    headId: ids.at(-1) ?? null,
  };
}

/** The part each read of the end holds. The read may still be dropped, so it counts as shown only
 *  from putOnScreen on. */
const parts = new WeakMap<object, ShownPart>();

/** Call it with what a read gave, as it goes on screen. */
export function putOnScreen(read: ThreadTree | readonly ThreadMessageLike[]): void {
  const part = parts.get(read);
  if (part !== undefined && part.threadId === shown.threadId) show(part);
}

export async function fetchThreadHistoryTree(
  threadId: string,
  signal?: AbortSignal,
): Promise<ThreadTree> {
  if (shown.threadId === threadId && shown.mainChat === 'unknown') await whenKnown(signal);
  for (;;) {
    const { firstSeq, mainChat } = shown;
    // From the first turn and not without a part: only a read that names one carries the times.
    if (shown.threadId !== threadId || mainChat !== true)
      return readPart(threadId, 'from=1', signal);
    const part = await readPart(
      threadId,
      firstSeq === undefined ? `turns=${String(PART_TURNS)}` : `from=${String(firstSeq)}`,
      signal,
    );
    const line = inOneLine(part);
    if (shown.threadId !== threadId) return line;
    // The end grew upwards meanwhile, or let go of turns: this read would undo that.
    if (shown.firstSeq === firstSeq) {
      parts.set(line, { ...shown, firstSeq: part.firstSeq, earlier: part.earlier });
      return line;
    }
  }
}

/** The branch the persisted thread opens on, for a caller that replaces the visible list. */
export async function fetchThreadHistory(
  threadId: string,
  signal?: AbortSignal,
): Promise<ThreadMessageLike[]> {
  const tree = await fetchThreadHistoryTree(threadId, signal);
  const messages = treeHeadPath(tree);
  const part = parts.get(tree);
  if (part !== undefined) parts.set(messages, part);
  return messages;
}

/** Some turns of the main chat, one after the other. */
export interface Stretch {
  readonly threadId: string;
  readonly messages: readonly ThreadMessageLike[];
  readonly firstSeq: number;
  readonly lastSeq: number;
  readonly earlier: boolean;
  readonly later: boolean;
}

/** The messages from the turn `seq` on. A part can begin before the turn it was asked from. */
function startOf(messages: readonly ThreadMessageLike[], seq: number): number {
  const at = messages.findIndex((message) => (backendSeqOf(message) ?? 0) >= seq);
  return at < 0 ? messages.length : at;
}

async function readStretch(
  threadId: string,
  cut: { readonly before: number } | { readonly from: number },
  signal: AbortSignal,
): Promise<Stretch> {
  const [name, seq] = 'from' in cut ? ['from', cut.from] : ['before', cut.before];
  const part = await readPart(
    threadId,
    `${name}=${String(seq)}&turns=${String(PART_TURNS)}`,
    signal,
  );
  const messages = treeHeadPath(inOneLine(part));
  const { firstSeq, earlier, later } = part;
  const lastSeq = 'from' in cut ? Math.max(cut.from, lastSeqOf(messages)) : cut.before - 1;
  return { threadId, messages, firstSeq, lastSeq, earlier, later };
}

/** The turn `seq`, with those around it. */
export async function fetchStretch(
  threadId: string,
  seq: number,
  signal: AbortSignal,
): Promise<Stretch> {
  const around = await readStretch(threadId, { from: Math.max(1, seq - TURNS_AHEAD) }, signal);
  // One long run can fill the part before it gets there.
  return around.lastSeq >= seq ? around : readStretch(threadId, { from: seq }, signal);
}

export function fetchBefore(threadId: string, seq: number, signal: AbortSignal): Promise<Stretch> {
  return readStretch(threadId, { before: seq }, signal);
}

export async function fetchAfter(stretch: Stretch, signal: AbortSignal): Promise<Stretch> {
  const from = stretch.lastSeq + 1;
  const next = await readStretch(stretch.threadId, { from }, signal);
  return { ...next, firstSeq: from, messages: next.messages.slice(startOf(next.messages, from)) };
}

export function joined(above: Stretch, below: Stretch): Stretch {
  return {
    ...above,
    messages: [...above.messages, ...below.messages],
    lastSeq: below.lastSeq,
    later: below.later,
  };
}

/** Whether nothing stands between the stretch and the end the page holds. */
export function reachesEnd({ lastSeq, later }: Stretch): boolean {
  return !later || (shown.firstSeq !== undefined && lastSeq + 1 >= shown.firstSeq);
}

/** The messages of a stretch that reaches the end, to put above it. */
export function putAboveEnd(stretch: Stretch): readonly ThreadMessageLike[] {
  const first = shown.firstSeq ?? 1;
  if (stretch.threadId !== shown.threadId || stretch.firstSeq >= first) return [];
  show({ ...shown, firstSeq: stretch.firstSeq, earlier: stretch.earlier });
  return stretch.messages.slice(0, startOf(stretch.messages, first));
}

/** Leaves the end its last part, once it holds too many: the message it begins with then. */
export function letGoOfParts(end: readonly ThreadMessageLike[]): string | undefined {
  const last = lastSeqOf(end);
  if (shown.firstSeq === undefined || last - shown.firstSeq < PARTS_HELD * PART_TURNS)
    return undefined;
  const begins = end.findLast(
    (message) =>
      message.role === 'user' && (backendSeqOf(message) ?? last) <= last - PART_TURNS + 1,
  );
  if (begins?.id === undefined) return undefined;
  show({ ...shown, firstSeq: backendSeqOf(begins), earlier: true });
  return begins.id;
}
