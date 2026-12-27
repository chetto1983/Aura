import { useCallback, type RefObject } from 'react';
import type { QueryClient } from '@tanstack/react-query';
import type { AppendMessage, ThreadMessageLike } from '@assistant-ui/react';
import { fetchConversation } from '../conversations/useConversations';
import type { AuraAttachmentAdapter } from './attachments/auraAttachmentAdapter';
import { resolveGarageMentions } from './composer/garageMentions';
import { resolveSlashSubmission } from './composer/skillTrigger';
import {
  appendMessageText,
  assistantErrorMessage,
  isAbortError,
  placeAssistant,
  userMessage,
} from './ExternalStoreChat_folds';
import type { StreamFoldDeps } from './ExternalStoreChat_streams';
import type { UseSteerSendResult } from './ExternalStoreChat_steer';
import { placeTurn } from './ExternalStoreChat_tree';
import { createFirstSend } from './firstSend';
import { leafSeqOf } from './messageSeq';
import { sendOrGiveBack } from './sendOrGiveBack';
import type { ElicitationSignal } from './sseAdapter_elicitation';
import { steerRun, SteerRefusal } from './steerRun';
import { giveBackUnsent } from './unsentText';
import { showHistory } from './workers/useWorkerReportRefresh';

// ExternalStoreChat_send — one message of the person, from the composer to its answer. Split out of
// ExternalStoreChat.tsx on touch (600-LOC cap).

type Shared = Pick<
  StreamFoldDeps,
  | 'threadId'
  | 'historyRequestRef'
  | 'historyAbortRef'
  | 'abortRef'
  | 'isRunningRef'
  | 'activeRunIdRef'
  | 'usageThreadRef'
  | 'setIsRunning'
  | 'setRunThreadId'
  | 'setMessages'
  | 'usageLifecycle'
  | 'prepareUsageBaseline'
  | 'invalidateRuntimeReads'
  | 'onArtifact'
  | 'streamErrorText'
  | 'connectionLostText'
>;

interface SendArgs extends Shared {
  /** Every message continues the last one stored, and one sent while a run goes on joins it. */
  readonly oneLine: boolean;
  readonly runGenerationRef: RefObject<number>;
  readonly madeThreadRef: RefObject<string | null>;
  readonly messagesRef: RefObject<ThreadMessageLike[]>;
  readonly effortRef: RefObject<string>;
  readonly elicitationRef: RefObject<{
    readonly threadId: string;
    readonly onSignal: (signal: ElicitationSignal) => void;
  }>;
  readonly queryClient: QueryClient;
  readonly onEnsureThread: ((text: string, effort: string) => Promise<string>) | undefined;
  readonly attachments: AuraAttachmentAdapter;
  readonly skills: Parameters<typeof resolveSlashSubmission>[1];
  readonly runCommand: (command: string) => void;
  readonly steer: Pick<UseSteerSendResult, 'trySend' | 'onFrame'>;
  readonly forgetStop: () => void;
  readonly createErrorText: string;
}

/** Gives a message to the run going on in the thread; false when none is there to take it. */
async function joinRun(threadId: string, text: string, signal: AbortSignal): Promise<boolean> {
  const { live_run_id: live = '' } = await fetchConversation(threadId, signal);
  if (live === '') return false;
  try {
    await steerRun(live, text).send(signal);
    return true;
  } catch (err) {
    if (err instanceof SteerRefusal) return false;
    throw err;
  }
}

export function useSend({
  threadId,
  oneLine,
  historyRequestRef,
  historyAbortRef,
  runGenerationRef,
  madeThreadRef,
  messagesRef,
  effortRef,
  elicitationRef,
  abortRef,
  isRunningRef,
  activeRunIdRef,
  usageThreadRef,
  setIsRunning,
  setRunThreadId,
  setMessages,
  usageLifecycle,
  prepareUsageBaseline,
  invalidateRuntimeReads,
  queryClient,
  onEnsureThread,
  onArtifact,
  attachments,
  skills,
  runCommand,
  steer,
  forgetStop,
  streamErrorText,
  connectionLostText,
  createErrorText,
}: SendArgs) {
  return useCallback(
    async (message: AppendMessage) => {
      historyRequestRef.current += 1;
      historyAbortRef.current?.abort();
      historyAbortRef.current = null;
      // The '/'-command is part of the message the operator typed, so the skill is read
      // back out of it here rather than held in a separate pinned-chip state.
      const { skill, command, text } = resolveSlashSubmission(appendMessageText(message), skills);
      const documentScope = resolveGarageMentions(text);
      // A command is not a message: a '/compact' typed out past a dismissed menu must run, not
      // reach the agent as a question.
      if (command !== null) {
        runCommand(command);
        return;
      }
      // D-10: with a live run this submit redirects it instead of starting one. Only without
      // attachments: the steer route is text-only (internal/steer.Push), so a file goes on.
      const textOnly = (message.attachments?.length ?? 0) === 0;
      if (textOnly && (await steer.trySend(text))) return;
      // The runtime only hands over attachments it has sent, so none is still uploading; the ASSET
      // id the run needs comes from the adapter's map, not from the attachment's client id.
      const readyAttachments = (message.attachments ?? []).flatMap((a) => {
        const asset = attachments.assetFor(a.id);
        return asset === undefined ? [] : [asset];
      });
      const readyAttachmentIds = readyAttachments.map((asset) => asset.id);
      // The run continues the branch on screen, whichever it is (spec 2026-10-27, D2).
      const parentSeq = leafSeqOf(messagesRef.current.find((m) => m.id === message.parentId));
      const user = userMessage(text, readyAttachments);
      forgetStop();
      setMessages((prev) => [...prev, user]);
      // By the message it answers and not by its place, which an earlier part moves. A history put
      // on screen meanwhile without that message holds the answer too.
      const answer = (place: typeof placeAssistant) => (reply: ThreadMessageLike) => {
        setMessages((prev) => {
          const asked = prev.findIndex(({ id }) => id === user.id);
          return asked < 0 ? prev : place(prev, asked + 1, reply);
        });
      };
      const fail = answer(placeAssistant);
      const reply = answer((prev, index, turn) => placeTurn(prev, index, turn, true));
      const first = createFirstSend(threadId.length === 0, queryClient);
      isRunningRef.current = true;
      runGenerationRef.current += 1;
      setIsRunning(true);

      const controller = new AbortController();
      abortRef.current = controller;
      const { signal } = controller;
      let runThreadId = threadId;
      let replyId: string | undefined;
      usageThreadRef.current = runThreadId;
      setRunThreadId(runThreadId);
      const usageRunId = usageLifecycle.start();
      try {
        if (runThreadId.length === 0 && onEnsureThread !== undefined) {
          runThreadId = await onEnsureThread(text, effortRef.current);
          if (!signal.aborted) madeThreadRef.current = runThreadId;
          usageThreadRef.current = runThreadId;
          setRunThreadId(runThreadId);
        }
        if (runThreadId.length === 0) {
          fail(assistantErrorMessage(createErrorText));
          return;
        }
        if (signal.aborted || !(await prepareUsageBaseline(runThreadId, usageRunId, signal))) {
          giveBackUnsent(runThreadId, text);
          return;
        }
        await sendOrGiveBack({
          threadId: runThreadId,
          userText: text,
          attachmentIds: readyAttachmentIds,
          ...(skill !== null ? { skill } : {}),
          ...(documentScope.length > 0 ? { documentScope } : {}),
          effort: effortRef.current,
          ...(parentSeq !== undefined ? { parentSeq } : {}),
          signal,
          connectionLostNote: connectionLostText,
          onRunId: (runId) => {
            activeRunIdRef.current = runId;
          },
          onSnapshotReplace: (history) => {
            showHistory(setMessages, history);
          },
          ...(onArtifact !== undefined ? { onArtifact } : {}),
          onSteer: steer.onFrame,
          onElicitation: (form) => {
            if (!signal.aborted && elicitationRef.current.threadId === runThreadId)
              elicitationRef.current.onSignal(form);
          },
          ...(oneLine && textOnly
            ? {
                onBusy: async () => {
                  const joined = await joinRun(runThreadId, text, signal);
                  // The run's own answer comes when the thread attaches to it.
                  if (joined) setMessages((prev) => prev.filter(({ id }) => id !== replyId));
                  return joined;
                },
              }
            : {}),
          onUpdate: (assistant, usage) => {
            replyId = assistant.id;
            first.answered(assistant.content);
            usageLifecycle.update(usageRunId, usage);
            reply(assistant);
          },
        });
      } catch (err) {
        if (!isAbortError(err)) fail(assistantErrorMessage(streamErrorText));
      } finally {
        usageLifecycle.settle(usageRunId);
        first.list();
        if (abortRef.current === controller) {
          isRunningRef.current = false;
          setIsRunning(false);
          abortRef.current = null;
          activeRunIdRef.current = null;
        }
        invalidateRuntimeReads(runThreadId);
      }
    },
    [
      threadId,
      oneLine,
      historyRequestRef,
      historyAbortRef,
      runGenerationRef,
      madeThreadRef,
      messagesRef,
      effortRef,
      elicitationRef,
      abortRef,
      isRunningRef,
      activeRunIdRef,
      usageThreadRef,
      setIsRunning,
      setRunThreadId,
      setMessages,
      usageLifecycle,
      prepareUsageBaseline,
      invalidateRuntimeReads,
      queryClient,
      onEnsureThread,
      onArtifact,
      attachments,
      skills,
      runCommand,
      steer,
      forgetStop,
      streamErrorText,
      connectionLostText,
      createErrorText,
    ],
  );
}
