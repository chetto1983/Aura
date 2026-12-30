import { useCallback, useEffect, useRef, type Dispatch, type SetStateAction } from 'react';
import { useTranslation } from 'react-i18next';
import { useQueryClient } from '@tanstack/react-query';
import type { ThreadMessageLike } from '@assistant-ui/react';
import {
  CONVERSATION_KEY,
  fetchConversation,
  type Conversation,
} from '../conversations/useConversations';
import type { StopRequest } from '../approvals/approvalState';
import { fetchOpenElicitations } from '../questions/elicitationApi';
import { attachRun } from './sseResume';
import { showHistory } from './workers/useWorkerReportRefresh';
import type { SteerNotice } from './sseAdapter';
import type { ElicitationQuestion, ElicitationSignal } from './sseAdapter_elicitation';

// ExternalStoreChat_liveRun — the RS-07 §4.2 reload-attach split out of
// ExternalStoreChat.tsx (600-LOC cap): when a thread opens while its detached
// run is still live (conversation DTO live_run_id), this hook appends a fresh
// running assistant message and folds the full-buffer replay through the same
// reducer, then continues live. The stream scaffolding (foldAppendedStream)
// stays in the component; this hook owns only the discovery + attach policy.

type AppendedStreamFold = (
  runThreadId: string,
  run: (
    controller: AbortController,
    onUpdate: (assistant: ThreadMessageLike) => void,
  ) => Promise<unknown>,
) => Promise<void>;

export interface LiveRunAttachArgs {
  readonly threadId: string;
  /** The conversation DTO's additive live_run_id (absent ⇒ nothing to attach). */
  readonly liveRunId: string | undefined;
  readonly historyReadiness: {
    readonly threadId: string;
    readonly status: 'loading' | 'ready' | 'error';
  };
  readonly isRunningRef: { readonly current: boolean };
  readonly activeRunIdRef: { current: string | null };
  readonly runGenerationRef?: { readonly current: number };
  /** The thread's Stop: its run is on its way out, and only shown again if Stop fails. */
  readonly stop?: StopRequest;
  readonly foldAppendedStream: AppendedStreamFold;
  readonly setMessages: Dispatch<SetStateAction<ThreadMessageLike[]>>;
  readonly onArtifact?: ((assetId: string | undefined) => void) | undefined;
  /** D-10's reattach-pump half: fires on an aura.steer frame observed by a reloaded tab. */
  readonly onSteer?: ((notice: SteerNotice) => void) | undefined;
  /** A mounted MCP server's forms, from the replay and from the run's own list. */
  readonly onElicitation?: ((signal: ElicitationSignal) => void) | undefined;
  readonly onElicitationSnapshot?:
    ((runId: string, questions: readonly ElicitationQuestion[]) => void) | undefined;
}

/** Give the arrival-ordered list a short head start. Slow GETs must not hide live forms;
 * their eventual snapshot restores order, then buffered resolutions win over that snapshot. */
function reconcileOpenForms(
  runId: string,
  onElicitation: (signal: ElicitationSignal) => void,
  isCurrent: () => boolean,
  signal: AbortSignal,
  onSnapshot: LiveRunAttachArgs['onElicitationSnapshot'],
): { onSignal: (signal: ElicitationSignal) => void; cancel: () => void } {
  const request = new AbortController();
  let queued: ElicitationSignal[] | null = [];
  let released = false;
  const release = () => {
    if (released) return;
    released = true;
    if (isCurrent()) for (const entry of queued ?? []) onElicitation(entry);
  };
  const timer = setTimeout(release, 1000);
  const abort = () => {
    clearTimeout(timer);
    queued = null;
    request.abort();
  };
  signal.addEventListener('abort', abort, { once: true });
  void fetchOpenElicitations(runId, request.signal)
    .then((questions) => {
      if (request.signal.aborted || !isCurrent()) return;
      if (onSnapshot !== undefined) onSnapshot(runId, questions);
      else for (const question of questions) onElicitation({ kind: 'question', question });
      if (released) for (const entry of queued ?? []) onElicitation(entry);
    })
    .catch(() => undefined)
    .finally(() => {
      clearTimeout(timer);
      signal.removeEventListener('abort', abort);
      release();
      queued = null;
    });
  const onSignal = (signal: ElicitationSignal) => {
    if (request.signal.aborted || !isCurrent()) return;
    if (queued !== null) queued.push(signal);
    if (released || queued === null) onElicitation(signal);
  };
  return { onSignal, cancel: abort };
}

export function useLiveRunAttach({
  threadId,
  liveRunId,
  historyReadiness,
  isRunningRef,
  activeRunIdRef,
  runGenerationRef,
  stop = 'none',
  foldAppendedStream,
  setMessages,
  onArtifact,
  onSteer,
  onElicitation,
  onElicitationSnapshot,
}: LiveRunAttachArgs): void {
  const { t } = useTranslation();
  const queryClient = useQueryClient();
  /** One reload-attach attempt per (thread, run): a 404/410 must not re-loop. */
  const attachedRunsRef = useRef<Set<string>>(new Set());
  const stoppingRunRef = useRef<string | null>(null);

  const attachLiveRun = useCallback(
    async (runId: string) => {
      const terminal = { observed: false };
      await foldAppendedStream(threadId, (controller, onUpdate) => {
        const generation = runGenerationRef?.current;
        activeRunIdRef.current = runId;
        const onForm =
          onElicitation === undefined
            ? undefined
            : reconcileOpenForms(
                runId,
                onElicitation,
                () =>
                  !controller.signal.aborted &&
                  !terminal.observed &&
                  runGenerationRef?.current === generation &&
                  (activeRunIdRef.current === runId ||
                    (activeRunIdRef.current === null && !isRunningRef.current)),
                controller.signal,
                onElicitationSnapshot,
              );
        return attachRun({
          threadId,
          runId,
          signal: controller.signal,
          connectionLostNote: t('chat.error.connectionLost'),
          onSnapshotReplace: (history) => {
            showHistory(setMessages, history);
          },
          onTerminal: () => {
            terminal.observed = true;
            onForm?.cancel();
          },
          ...(onArtifact !== undefined ? { onArtifact } : {}),
          ...(onSteer !== undefined ? { onSteer } : {}),
          ...(onForm !== undefined ? { onElicitation: onForm.onSignal } : {}),
          onUpdate: (assistant) => {
            onUpdate(assistant);
            setMessages(withoutRowsReplayedByRun);
          },
        });
      });
      if (!terminal.observed) return;

      // A terminal frame is authoritative. The server closes the SSE subscriber
      // immediately before removing this run from LiveForThread, so endRun's
      // conversation invalidation can race that tiny window and cache the old
      // live_run_id again. Cancel that stale refetch and settle the cache from
      // the terminal event; later ordinary reads remain server-authoritative.
      const queryKey = [CONVERSATION_KEY, threadId] as const;
      await queryClient.cancelQueries({ queryKey, exact: true });
      queryClient.setQueryData<Conversation>(queryKey, (current) => {
        if (!current) return current;
        const { live_run_id: liveRunId, ...settled } = current;
        return liveRunId === runId ? settled : current;
      });
    },
    [
      foldAppendedStream,
      threadId,
      t,
      onArtifact,
      onSteer,
      onElicitation,
      onElicitationSnapshot,
      runGenerationRef,
      isRunningRef,
      activeRunIdRef,
      setMessages,
      queryClient,
    ],
  );

  // Reload-attach discovery (design §4.2): once the snapshot is rendered, a set
  // live_run_id re-attaches the thread's in-flight run. One attempt per
  // (thread, run) — a 404/410 fallback must not re-loop through the
  // invalidate → refetch → attach cycle — and a FRESH conversation read guards
  // the stale-cache race (run finished between conversation fetch and
  // history-ready ⇒ the snapshot already renders the turn; attaching again
  // would replay it twice).
  useEffect(() => {
    if (threadId.length === 0 || liveRunId === undefined || liveRunId.length === 0) return;
    if (historyReadiness.threadId !== threadId || historyReadiness.status !== 'ready') return;
    const key = `${threadId}:${liveRunId}`;
    if (stop === 'asking') {
      stoppingRunRef.current = key;
      return;
    }
    if (stoppingRunRef.current === key) {
      if (stop === 'failed') attachedRunsRef.current.delete(key);
      else attachedRunsRef.current.add(key);
    }
    stoppingRunRef.current = null;
    if (isRunningRef.current) return;
    if (attachedRunsRef.current.has(key)) return;
    attachedRunsRef.current.add(key);
    void fetchConversation(threadId)
      .then((fresh) => {
        if (fresh.live_run_id !== liveRunId || isRunningRef.current) return undefined;
        return attachLiveRun(liveRunId);
      })
      .catch(() => undefined);
  }, [threadId, liveRunId, historyReadiness, isRunningRef, stop, attachLiveRun]);
}

/**
 * The attached turn is the last message and was rebuilt from the run's full replay, but the
 * snapshot already holds the rows the run persisted as it went: its tool calls and their
 * results. Seen in the paid media run of 2026-09-17 as tool_search and a delivered clip shown
 * twice. So a row the run persisted goes whole, its preamble text with it. The parked turn is
 * the one exception: a continuation replays its accepted call under its own id, but the turn
 * belongs to the run before. Only the replayed calls leave it; its text, declined calls and run
 * siblings stay where the snapshot drew them. Returns the same array when nothing changes.
 */
export function withoutRowsReplayedByRun(messages: ThreadMessageLike[]): ThreadMessageLike[] {
  // Not always the last: a message that joined the run stands after its turn.
  const at = messages.findLastIndex(({ role }) => role === 'assistant');
  const replayed = messages[at];
  if (replayed === undefined) return messages;
  const replayedIds = toolCallIds(replayed);
  if (replayedIds.size === 0) return messages;
  const earlier = messages.slice(0, at);
  const isReplayed = (part: MessagePart) =>
    part.type === 'tool-call' &&
    typeof part.toolCallId === 'string' &&
    replayedIds.has(part.toolCallId);
  const kept = earlier.flatMap((message) => {
    if (typeof message.content === 'string' || !message.content.some(isReplayed)) return [message];
    if (!isParkedTurn(message.content, isReplayed)) return [];
    const content = message.content.filter((part) => !isReplayed(part));
    return content.length === 0 ? [] : [{ ...message, content }];
  });
  const unchanged = kept.length === earlier.length && kept.every((m, i) => m === earlier[i]);
  return unchanged ? messages : [...kept, ...messages.slice(at)];
}

type MessagePart = Exclude<ThreadMessageLike['content'], string>[number];

/** The run replays every call it made, so a row of its own has none left out and none parked.
 *  The parked turn has one or the other: siblings and declined calls from the run before, or the
 *  accepted call the snapshot marks as waiting for this continuation (D20) or, once it ran, as
 *  parked (FW1b P219). */
function isParkedTurn(
  content: readonly MessagePart[],
  isReplayed: (part: MessagePart) => boolean,
): boolean {
  return content.some(
    (part) =>
      part.type === 'tool-call' &&
      (!isReplayed(part) ||
        ('awaitingInput' in part && part.awaitingInput === true) ||
        ('parked' in part && part.parked === true)),
  );
}

function toolCallIds(message: ThreadMessageLike): Set<string> {
  const ids = new Set<string>();
  if (typeof message.content === 'string') return ids;
  for (const part of message.content) {
    if (part.type === 'tool-call' && typeof part.toolCallId === 'string') ids.add(part.toolCallId);
  }
  return ids;
}
