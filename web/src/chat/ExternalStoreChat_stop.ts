import { useCallback, useRef, useState, type RefObject, type SetStateAction } from 'react';
import type { ThreadMessageLike } from '@assistant-ui/react';
import { HttpError } from '../api/json';
import type { ThreadLifecycle } from '../approvals/openThread';
import type { ThreadApprovalGroup } from '../approvals/approvalGroup';
import type { StopRequest } from '../approvals/approvalState';
import type { ApprovalResolution } from '../approvals/useThreadApprovals';
import { stopRunning } from './ExternalStoreChat_folds';
import { cancelRun, stopConversation } from './sseResume';

// ExternalStoreChat_stop — the person's Stop (spec 2026-12-24, "Stop after Invia"). A run started
// by a message is cancelled by its id. One that goes on from an answer is stopped through its
// conversation, id or not: only that also closes what was approved and has not begun. The request
// follows the replies to the answers given, never beside them: one stored after the Stop would
// still be carried out.

/** Between the first request and the only other one. */
const RETRY_PAUSE_MS = 1000;

interface ThreadStop {
  /** Answers given here that the thread is not done with: from the press to the end of the run. */
  readonly going: number;
  /** An approved call waits for another card to be answered. */
  readonly held: boolean;
  readonly request: StopRequest;
}

const QUIET: ThreadStop = { going: 0, held: false, request: 'none' };
const NO_THREADS: Readonly<Record<string, ThreadStop>> = {};

/** An answer given here, until the thread is done with it. */
interface Answer {
  readonly threadId: string;
  readonly token: string;
  readonly given: Promise<void>;
  readonly settle: () => void;
  replied: boolean;
}

/** The thread's cards, told what Stop makes of what was approved in them. */
type StoppedCards = Pick<ThreadApprovalGroup, 'stopping' | 'stopped'>;

export interface StopArgs {
  readonly threadId: string;
  readonly abortRef: RefObject<AbortController | null>;
  readonly activeRunIdRef: RefObject<string | null>;
  /** The run that no message started here: the resume of an answer, or a live one attached to. */
  readonly goesOnRef: RefObject<AbortController | null>;
  readonly usageThreadRef: RefObject<string | null>;
  readonly setMessages: (update: SetStateAction<ThreadMessageLike[]>) => void;
  readonly foldResumeRun: (threadId: string) => Promise<void>;
  readonly afterAnswer: (threadId: string, follow: () => Promise<void>) => Promise<void>;
  readonly invalidateRuntimeReads: (threadId: string) => void;
}

export interface Stop {
  /** Of the thread on screen. */
  readonly state: ThreadStop;
  readonly press: (cards: StoppedCards) => void;
  /** Resumes a thread from its last answer, unless it is being stopped. */
  readonly goOn: (threadId: string) => Promise<void>;
  /** The thread's answers, followed on their way to the server and back. */
  readonly follow: (answers: Omit<ThreadLifecycle, 'isStopping'>) => ThreadLifecycle;
  /** Takes away what the last Stop said: read, or a message was sent since. */
  readonly dismiss: () => void;
}

const canPass = (error: unknown) =>
  !(error instanceof HttpError) || error.status === 409 || error.status >= 500;

/** Whether an approved call still waits for another card, after this answer. */
function heldAfter(was: boolean, { action, approval, outcome }: ApprovalResolution): boolean {
  if (outcome === 'pending') return was || (action === 'accept' && approval.kind === 'approval');
  // A worker's card or a schedule's: the thread's own calls are as they were.
  return outcome === 'approved' || outcome === 'rejected' ? was : false;
}

export function useStop({
  threadId,
  abortRef,
  activeRunIdRef,
  goesOnRef,
  usageThreadRef,
  setMessages,
  foldResumeRun,
  afterAnswer,
  invalidateRuntimeReads,
}: StopArgs): Stop {
  // By thread: a Stop finishes on the thread it was pressed on, also when another one is open.
  const threads = useRef(NO_THREADS);
  const [shown, setShown] = useState(NO_THREADS);
  const given = useRef(new Map<string, Answer>());
  /** Threads whose answers, given before the Stop, start no run. */
  const stopped = useRef(new Set<string>());

  const stateOf = useCallback((id: string) => threads.current[id] ?? QUIET, []);
  const change = useCallback(
    (id: string, patch: Partial<ThreadStop>) => {
      const next = { ...stateOf(id), ...patch };
      threads.current = { ...threads.current, [id]: next };
      setShown(threads.current);
      if (next.going === 0 && next.request !== 'asking') stopped.current.delete(id);
    },
    [stateOf],
  );

  const awaited = useCallback(
    (id: string) =>
      [...given.current.values()].filter((answer) => answer.threadId === id && !answer.replied),
    [],
  );
  const everyReply = useCallback(
    async (id: string) => {
      for (let left = awaited(id); left.length > 0; left = awaited(id)) {
        await Promise.all(left.map((answer) => answer.given));
      }
    },
    [awaited],
  );

  /** Whether the person has gone on since the Stop, with an answer or a message: asked again, it
   *  would stop that too. */
  const wentOn = useCallback(
    (id: string) => {
      const run = abortRef.current;
      const sent = run !== null && run !== goesOnRef.current && usageThreadRef.current === id;
      return sent || !stopped.current.has(id);
    },
    [abortRef, goesOnRef, usageThreadRef],
  );

  const request = useCallback(
    async (id: string): Promise<boolean> => {
      for (let again = false; ; again = true) {
        try {
          await stopConversation(id);
          return true;
        } catch (error) {
          console.error('aura: stop failed', error);
          if (again || !canPass(error)) return false;
        }
        await new Promise((resolve) => setTimeout(resolve, RETRY_PAUSE_MS));
        if (wentOn(id)) return false;
      }
    },
    [wentOn],
  );

  const ask = useCallback(
    async (id: string, cards: StoppedCards) => {
      if (stateOf(id).request === 'asking') return;
      stopped.current.add(id);
      change(id, { request: 'asking' });
      await everyReply(id);
      const taken = await request(id);
      change(id, taken ? { request: 'stopped', held: false } : { request: 'failed' });
      cards.stopped(id, taken);
      invalidateRuntimeReads(id);
      await afterAnswer(id, () => Promise.resolve());
    },
    [afterAnswer, change, everyReply, invalidateRuntimeReads, request, stateOf],
  );

  const cancel = useCallback(
    async (id: string, runId: string) => {
      try {
        await cancelRun(runId);
      } catch (error) {
        console.error('aura: run cancel failed', error);
        // The server knows of no such run: it is over, or it ended with its request.
        if (error instanceof HttpError && error.status === 404) return;
        change(id, { request: 'failed' });
        invalidateRuntimeReads(id);
      }
    },
    [change, invalidateRuntimeReads],
  );

  const press = useCallback(
    (cards: StoppedCards) => {
      const run = abortRef.current;
      if (run?.signal.aborted === true) return;
      const { going, held, request: asked } = stateOf(threadId);
      const runId = activeRunIdRef.current;
      const fromMessage = run !== null && run !== goesOnRef.current;
      // It only lets go of the stream: a run of the server's own goes on without it.
      run?.abort();
      activeRunIdRef.current = null;
      setMessages(stopRunning);
      if (fromMessage && runId !== null) void cancel(threadId, runId);
      const goesOn = run === null ? held || asked === 'failed' : !fromMessage;
      if (!goesOn && going === 0) return;
      if (run === null) {
        const answers = [...given.current.values()].filter(
          (answer) => answer.threadId === threadId,
        );
        cards.stopping(new Set(answers.map((answer) => answer.token)));
      }
      void ask(threadId, cards);
    },
    [abortRef, activeRunIdRef, ask, cancel, goesOnRef, setMessages, stateOf, threadId],
  );

  const goOn = useCallback(
    async (id: string) => {
      if (!stopped.current.has(id)) await foldResumeRun(id);
    },
    [foldResumeRun],
  );

  const follow = useCallback(
    (answers: Omit<ThreadLifecycle, 'isStopping'>): ThreadLifecycle => {
      const replied = (attemptId: string) => {
        const answer = given.current.get(attemptId);
        if (answer === undefined) return;
        answer.replied = true;
        answer.settle();
      };
      /** Runs what the thread makes of the reply, which lasts as long as the run it starts. */
      const over = async (
        { approval, action, attemptId }: ApprovalResolution,
        done: () => unknown,
      ) => {
        const id = approval.conversation_id;
        try {
          await done();
        } finally {
          given.current.delete(attemptId);
          if (action !== 'cancel') change(id, { going: stateOf(id).going - 1 });
        }
      };
      return {
        onResolutionStarted: (attempt) => {
          const id = attempt.approval.conversation_id;
          // "Cancel run" ends the turn by itself.
          if (attempt.action !== 'cancel') {
            // An answer given after a Stop goes on as usual.
            if (awaited(id).length === 0) stopped.current.delete(id);
            let settle: () => void = () => undefined;
            const reply = new Promise<void>((resolve) => {
              settle = resolve;
            });
            given.current.set(attempt.attemptId, {
              threadId: id,
              token: attempt.approval.token,
              given: reply,
              settle,
              replied: false,
            });
            const { going, request: asked } = stateOf(id);
            change(id, { going: going + 1, request: asked === 'asking' ? asked : 'none' });
          }
          return answers.onResolutionStarted(attempt);
        },
        onResolutionFailed: (attempt) => {
          replied(attempt.attemptId);
          return over(attempt, () => answers.onResolutionFailed(attempt));
        },
        onResolved: (resolution) => {
          const id = resolution.approval.conversation_id;
          replied(resolution.attemptId);
          change(id, { held: heldAfter(stateOf(id).held, resolution) });
          return over(resolution, () => answers.onResolved(resolution));
        },
        isStopping: (id) => stopped.current.has(id),
      };
    },
    [awaited, change, stateOf],
  );

  const dismiss = useCallback(() => {
    if (stateOf(threadId).request !== 'asking') change(threadId, { request: 'none' });
  }, [change, stateOf, threadId]);

  return { state: shown[threadId] ?? QUIET, press, goOn, follow, dismiss };
}
