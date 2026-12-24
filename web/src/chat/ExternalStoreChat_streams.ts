import { useCallback, type RefObject } from 'react';
import type { ThreadMessageLike } from '@assistant-ui/react';
import {
  assistantErrorMessage,
  cutTurn,
  hasAnswerText,
  isAbortError,
  toolCallIdsInOrder,
} from './ExternalStoreChat_folds';
import { messageInterruptedReason } from './interruptedRound';
import { placeTurn } from './ExternalStoreChat_tree';
import { streamPost, type TurnUsage } from './sseAdapter';
import type { ElicitationSignal } from './sseAdapter_elicitation';
import { fetchThreadHistory } from './threadHistory';
import { withHistory } from './workers/useWorkerReportRefresh';

// ExternalStoreChat_streams — the scaffolding every non-primary stream shares: cancel the
// history load in flight, take the run lock, open one AbortController, spend one usage
// lifecycle, fold the assistant turn in, surface an error as a turn, and settle.
//
// Split out of ExternalStoreChat.tsx on touch (600-LOC cap, the _folds/_assets/_branches/
// _liveRun precedent). The three callers — a re-run from a branch point, the HITL resume, and
// the RS-07 live-run attach — differ only in WHICH message the update replaces; everything
// around that is identical, and it stayed identical only because it was written once.

export interface StreamFoldDeps {
  readonly threadId: string;
  /** Bumped to invalidate an in-flight history load, whose response must not overwrite the
   * turn this stream is about to produce. */
  readonly historyRequestRef: RefObject<number>;
  readonly runGenerationRef?: RefObject<number>;
  readonly historyAbortRef: RefObject<AbortController | null>;
  readonly abortRef: RefObject<AbortController | null>;
  readonly isRunningRef: RefObject<boolean>;
  readonly activeRunIdRef: RefObject<string | null>;
  /** The last run appended here, which no message started: Stop ends it through its conversation. */
  readonly goesOnRef: RefObject<AbortController | null>;
  readonly usageThreadRef: RefObject<string | null>;
  readonly setIsRunning: (running: boolean) => void;
  /** Names the thread the run belongs to, for the presence (chatActivity.ts). */
  readonly setRunThreadId: (threadId: string) => void;
  readonly setMessages: (update: React.SetStateAction<ThreadMessageLike[]>) => void;
  readonly usageLifecycle: {
    readonly start: () => number;
    readonly update: (runId: number, usage: TurnUsage | undefined) => void;
    readonly settle: (runId: number) => void;
  };
  readonly prepareUsageBaseline: (
    threadId: string,
    usageRunId: number,
    signal: AbortSignal,
  ) => Promise<boolean>;
  readonly invalidateRuntimeReads: (id?: string) => void;
  readonly onArtifact?: ((assetId: string | undefined) => void) | undefined;
  /** A mounted MCP server's forms. Only the HITL resume can meet one: it runs detached through
   *  /agent/run, while a branch re-run streams with no asker (conversations_branch_api.go). */
  readonly onElicitation?: ((signal: ElicitationSignal) => void) | undefined;
  /** The message shown in place of the assistant turn when the stream fails. */
  readonly streamErrorText: string;
  /** The same for a run that had begun a call: there is nothing to send again. */
  readonly connectionLostText: string;
}

/** How long a cut run waits for the history that says how it went. */
const HISTORY_READ_MS = 10_000;

const replaceLast = (messages: ThreadMessageLike[], message: ThreadMessageLike) => [
  ...messages.slice(0, -1),
  message,
];

export interface StreamFolds {
  /** Re-run from a point: the whole visible list is replaced by `base` + the fresh turn.
   *  sentUser says `base` ends with the user message this re-run sends (an edit). */
  readonly foldReRun: (
    url: string,
    body: unknown,
    base: ThreadMessageLike[],
    sentUser: boolean,
  ) => Promise<void>;
  /** Append a fresh assistant turn to the current list, replacing it as the stream grows. */
  readonly foldAppendedStream: (
    runThreadId: string,
    run: (
      controller: AbortController,
      onUpdate: (assistant: ThreadMessageLike, usage: TurnUsage | undefined) => void,
    ) => Promise<unknown>,
  ) => Promise<void>;
  /** The HITL resume: a run with no fresh user message. When the server already went on, or does so
   *  by itself later, there is no run to show: the thread reads its history instead. */
  readonly foldResumeRun: (resumeThreadId: string) => Promise<void>;
}

export function useStreamFolds(deps: StreamFoldDeps): StreamFolds {
  const {
    threadId,
    historyRequestRef,
    runGenerationRef,
    historyAbortRef,
    abortRef,
    isRunningRef,
    activeRunIdRef,
    goesOnRef,
    usageThreadRef,
    setIsRunning,
    setRunThreadId,
    setMessages,
    usageLifecycle,
    prepareUsageBaseline,
    invalidateRuntimeReads,
    onArtifact,
    onElicitation,
    streamErrorText,
    connectionLostText,
  } = deps;

  /** Take the run: drop the history load in flight, claim the abort slot, start the clock. */
  const beginRun = useCallback(
    (runThreadId: string): AbortController => {
      historyRequestRef.current += 1;
      if (runGenerationRef !== undefined) runGenerationRef.current += 1;
      historyAbortRef.current?.abort();
      historyAbortRef.current = null;
      const controller = new AbortController();
      abortRef.current = controller;
      usageThreadRef.current = runThreadId;
      isRunningRef.current = true;
      setIsRunning(true);
      setRunThreadId(runThreadId);
      return controller;
    },
    [
      abortRef,
      historyAbortRef,
      historyRequestRef,
      runGenerationRef,
      isRunningRef,
      setIsRunning,
      setRunThreadId,
      usageThreadRef,
    ],
  );

  /** Release it, but only if this controller is still the live one: a stream that lost the
   * slot to a newer run must not clear the newer run's state on its way out. */
  const endRun = useCallback(
    (controller: AbortController, runThreadId: string, usageRunId: number) => {
      usageLifecycle.settle(usageRunId);
      if (abortRef.current === controller) {
        isRunningRef.current = false;
        setIsRunning(false);
        abortRef.current = null;
        activeRunIdRef.current = null;
      }
      invalidateRuntimeReads(runThreadId);
    },
    [abortRef, activeRunIdRef, invalidateRuntimeReads, isRunningRef, setIsRunning, usageLifecycle],
  );

  const foldReRun = useCallback(
    async (url: string, body: unknown, base: ThreadMessageLike[], sentUser: boolean) => {
      const controller = beginRun(threadId);
      const usageRunId = usageLifecycle.start();
      try {
        if (!(await prepareUsageBaseline(threadId, usageRunId, controller.signal))) return;
        await streamPost({
          url,
          body,
          signal: controller.signal,
          ...(onArtifact !== undefined ? { onArtifact } : {}),
          onUpdate: (assistant, usage) => {
            usageLifecycle.update(usageRunId, usage);
            setMessages(placeTurn(base, base.length, assistant, sentUser));
          },
        });
      } catch (error) {
        if (!isAbortError(error)) {
          setMessages([...base, assistantErrorMessage(streamErrorText)]);
        }
      } finally {
        endRun(controller, threadId, usageRunId);
      }
    },
    [
      beginRun,
      endRun,
      onArtifact,
      prepareUsageBaseline,
      setMessages,
      streamErrorText,
      threadId,
      usageLifecycle,
    ],
  );

  /** Puts the thread's saved state in place of what is on screen. Unread, or with another thread on
   *  screen, what the thread said stays. unanswered is said after a turn that has no ending yet. */
  const readAgain = useCallback(
    async (runThreadId: string, signal: AbortSignal, unanswered?: string) => {
      const history = await fetchThreadHistory(runThreadId, signal).catch(() => undefined);
      if (history === undefined || signal.aborted) return;
      const last = history.at(-1);
      const ended =
        last?.role === 'assistant' &&
        toolCallIdsInOrder([last]).length === 0 &&
        (hasAnswerText(last) || messageInterruptedReason(last) !== undefined);
      const said = ended || unanswered === undefined ? [] : [assistantErrorMessage(unanswered)];
      setMessages((prev) => [...withHistory(prev, history), ...said]);
    },
    [setMessages],
  );

  const foldAppendedStream = useCallback<StreamFolds['foldAppendedStream']>(
    async (runThreadId, run) => {
      const controller = beginRun(runThreadId);
      goesOnRef.current = controller;
      let turn: ThreadMessageLike | undefined;
      const usageRunId = usageLifecycle.start();
      try {
        if (!(await prepareUsageBaseline(runThreadId, usageRunId, controller.signal))) return;
        await run(controller, (assistant, usage) => {
          usageLifecycle.update(usageRunId, usage);
          const first = turn === undefined;
          turn = assistant;
          setMessages((prev) => (first ? [...prev, assistant] : replaceLast(prev, assistant)));
        });
      } catch (error) {
        if (!isAbortError(error)) {
          const cut = turn === undefined ? undefined : cutTurn(turn, connectionLostText);
          const message = cut ?? assistantErrorMessage(streamErrorText);
          setMessages((prev) =>
            turn === undefined ? [...prev, message] : replaceLast(prev, message),
          );
          // Before the run is let go: a live one is attached again on top of what is read.
          const late = setTimeout(() => {
            controller.abort();
          }, HISTORY_READ_MS);
          await readAgain(
            runThreadId,
            controller.signal,
            cut === undefined ? streamErrorText : undefined,
          );
          clearTimeout(late);
        }
      } finally {
        endRun(controller, runThreadId, usageRunId);
      }
    },
    [
      beginRun,
      connectionLostText,
      endRun,
      goesOnRef,
      prepareUsageBaseline,
      readAgain,
      setMessages,
      streamErrorText,
      usageLifecycle,
    ],
  );

  const foldResumeRun = useCallback(
    (resumeThreadId: string) =>
      foldAppendedStream(resumeThreadId, (controller, onUpdate) =>
        streamPost({
          url: '/agent/run',
          body: { threadId: resumeThreadId, messages: [] },
          signal: controller.signal,
          ...(onArtifact !== undefined ? { onArtifact } : {}),
          ...(onElicitation !== undefined ? { onElicitation } : {}),
          onUpdate,
          onNoRun: async () => {
            setMessages((prev) => prev.slice(0, -1));
            await readAgain(resumeThreadId, controller.signal);
          },
        }),
      ),
    [foldAppendedStream, onArtifact, onElicitation, readAgain, setMessages],
  );

  return { foldReRun, foldAppendedStream, foldResumeRun };
}
