import type { ThreadMessageLike } from '@assistant-ui/react';
import { listThreadAssets } from './attachments/api';
import type { Asset } from './attachments/types';
import { attachAssetsToUserMessages } from './ExternalStoreChat_folds';
import { mapTreeMessages } from './ExternalStoreChat_tree';
import { backendSeqOf } from './messageSeq';
import {
  fetchThreadPart,
  treeHeadPath,
  type ThreadPart,
  type ThreadTree,
} from './sseAdapter_snapshot';

// threadHistory — what the chat on screen reads of its history. The main chat never ends, so it is
// read from its end and grows upwards; any other chat is read whole. Every read after the first
// asks for all that is on screen, so whoever refreshes the chat need not know which kind it is.

const PART_TURNS = 60;

/** How much of the main chat is on screen. No thread: the chat on screen is read whole. */
interface ShownPart {
  readonly threadId: string;
  /** Undefined until a first part is read. */
  readonly firstSeq: number | undefined;
  readonly earlier: boolean;
}

const WHOLE: ShownPart = { threadId: '', firstSeq: undefined, earlier: false };
let shown = WHOLE;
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

/** Names the chat about to be read, before its first read. */
export function openHistory(threadId: string, mainChat: boolean): void {
  show(mainChat ? { ...WHOLE, threadId } : WHOLE);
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

/** The part each read of the main chat holds. The read may still be dropped, so it counts as shown
 *  only from putOnScreen on. */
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
  // From the first turn and not without a part: only a read that names one carries the times.
  if (shown.threadId !== threadId) return readPart(threadId, 'from=1', signal);
  for (;;) {
    const first = shown.firstSeq;
    const wanted = first === undefined ? `turns=${String(PART_TURNS)}` : `from=${String(first)}`;
    const part = await readPart(threadId, wanted, signal);
    const line = inOneLine(part);
    if (shown.threadId !== threadId) return line;
    // Not when an earlier part came on screen meanwhile: this one would take it away.
    if (shown.firstSeq === undefined || part.firstSeq <= shown.firstSeq) {
      parts.set(line, { threadId, firstSeq: part.firstSeq, earlier: part.earlier });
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

/** The messages to put above those on screen: the part before them, or all from the turn `from`. */
export async function fetchEarlierHistory(
  threadId: string,
  from: number | undefined,
  signal: AbortSignal,
): Promise<ThreadMessageLike[]> {
  const first = shown.firstSeq ?? 1;
  const part = await readPart(
    threadId,
    from === undefined
      ? `before=${String(first)}&turns=${String(PART_TURNS)}`
      : `from=${String(from)}`,
    signal,
  );
  const messages = treeHeadPath(inOneLine(part));
  const known = messages.findIndex((message) => (backendSeqOf(message) ?? 0) >= first);
  const above = known < 0 ? messages : messages.slice(0, known);
  parts.set(above, { threadId, firstSeq: part.firstSeq, earlier: part.earlier });
  return above;
}
