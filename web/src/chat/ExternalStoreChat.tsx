import { useCallback, useMemo, useEffect, useLayoutEffect, useRef, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { useQueryClient } from '@tanstack/react-query';
import {
  AssistantRuntimeProvider,
  AuiIf,
  ThreadPrimitive,
  useExternalStoreRuntime,
  type AppendMessage,
  type ThreadMessageLike,
} from '@assistant-ui/react';
import { ACTIVITY_KEY } from '../activity/activityApi';
import { useConversationTitle } from '../conversations/useConversationTitle';
import {
  CONVERSATION_KEY,
  CONVERSATION_ROT_EVENTS_KEY,
  useConversation,
} from '../conversations/useConversations';
import { useApprovalGroup, waits } from '../approvals/approvalGroup';
import { leadCardId } from '../approvals/leadCard';
import { ThreadApprovalCards } from '../approvals/ThreadApprovalCards';
import { useThreadMessageDrafts } from '../approvals/useThreadMessageDrafts';
import { useThreadApprovals } from '../approvals/useThreadApprovals';
import { usePublishOpenThread, type ThreadLifecycle } from '../approvals/openThread';
import { ToolCallReceiptsProvider } from '../questions/ToolCallReceipts';
import { isPendingQuestion, useThreadElicitations } from '../questions/useThreadElicitations';
import type { Approval } from '../approvals/useApprovals';
import { Composer } from './Composer';
import { EmptyThreadStarters } from './EmptyThreadStarters';
import { createAuraAttachmentAdapter } from './attachments/auraAttachmentAdapter';
import { useComposerSkills } from './composer/useComposerSkills';
import { resolveGarageMentions } from './composer/garageMentions';
import { resolveSlashSubmission } from './composer/skillTrigger';
import { CompactionMarker } from './compaction/CompactionMarker';
import { CompactionStatus } from './compaction/CompactionStatus';
import { useThreadCompaction } from './compaction/useThreadCompaction';
import { useReasoningCapabilities } from './composer/useReasoningCapabilities';
import { useReasoningEffort } from './composer/useReasoningEffort';
import { CollectedJobsContext } from './generation/collectedJobsContext';
import { collectedJobIds } from './generation/generationState';
import { AssistantMessage, UserMessage } from './ExternalStoreChat_messages';
import { usePublishChatActivity } from './presence/chatActivity';
import {
  appendMessageText,
  assistantErrorMessage,
  endsInError,
  endsParked,
  isAbortError,
  placeAssistant,
  settleApproval,
  stopRunning,
  toolCallIdsInOrder,
  userMessage,
} from './ExternalStoreChat_folds';
import { useAssetActions } from './ExternalStoreChat_assets';
import { useStreamFolds } from './ExternalStoreChat_streams';
import { useBranchEdits } from './ExternalStoreChat_branches';
import { useThreadHistory } from './ExternalStoreChat_history';
import { useThreadWorkOpen, WorkOpenContext } from './workOpen';
import { hostMessages, placeTurn } from './ExternalStoreChat_tree';
import { leafSeqOf } from './messageSeq';
import { useLiveRunAttach } from './ExternalStoreChat_liveRun';
import { useSteerSend } from './ExternalStoreChat_steer';
import { ThreadViewport } from './ExternalStoreChat_viewport';
import { SteerNotice } from './SteerNotice';
import { NotifyOffer } from './NotifyOffer';
import { cancelRun, streamRunResilient } from './sseResume';
import { useRunUsageLifecycle } from './runUsage';
import { useRunUsageBaseline } from './useRunUsageBaseline';
import type { ExternalStoreChatProps } from './ExternalStoreChat_props';
export type { ExternalStoreChatProps } from './ExternalStoreChat_props';
import { AutoSpeak } from './voice/AutoSpeak';
import { VoiceOverlay } from './voice/VoiceOverlay';
import { useVoiceRuntime } from './voice/useVoiceRuntime';
import { useApprovalFocus } from './useApprovalFocus';
import { useWorkerReportRefresh } from './workers/useWorkerReportRefresh';

const ignoreDraftPrompt = () => undefined;
const NO_APPROVALS: readonly Approval[] = [];

export function ExternalStoreChat({
  threadId,
  onEnsureThread,
  onUsage,
  onUsageBaseline,
  allocateUsageRunId,
  onArtifact,
  draftPrompt,
  onDraftPromptConsumed,
  onRequestDraftPrompt = ignoreDraftPrompt,
  openAt,
}: ExternalStoreChatProps) {
  const { t } = useTranslation();
  const queryClient = useQueryClient();
  const [messages, setMessages] = useState<ThreadMessageLike[]>([]);
  // onNew reads the branch on screen to continue it; the runtime is created after the effects
  // that import into it.
  const messagesRef = useRef(messages);
  const runtimeRef = useRef<ReturnType<typeof useExternalStoreRuntime> | null>(null);
  useLayoutEffect(() => {
    messagesRef.current = messages;
  }, [messages]);
  const [isRunning, setIsRunning] = useState(false);
  // The thread the run belongs to, for the presence above the chat (chatActivity.ts).
  const [runThreadId, setRunThreadId] = useState('');
  const abortRef = useRef<AbortController | null>(null);
  const historyAbortRef = useRef<AbortController | null>(null);
  const historyRequestRef = useRef(0);
  const runGenerationRef = useRef(0);
  const isRunningRef = useRef(false);
  /** The live runId of the stream this tab drives/watches — the §4.4 cancel key. */
  const activeRunIdRef = useRef<string | null>(null);
  const usageThreadRef = useRef<string | null>(null);
  const usageLifecycle = useRunUsageLifecycle(onUsage, allocateUsageRunId);
  const prepareUsageBaseline = useRunUsageBaseline(onUsageBaseline);
  const composerInputRef = useRef<HTMLTextAreaElement | null>(null);
  const [composerInput, setComposerInput] = useState<HTMLTextAreaElement | null>(null);
  const approvalFocusRef = useRef<(next: Approval | undefined) => void>(() => undefined);
  const dispatchApprovalFocus = useCallback((next: Approval | undefined) => {
    approvalFocusRef.current(next);
  }, []);
  // The upload lifecycle is the runtime's now (assistant-ui AttachmentAdapter), not a hook
  // holding component state beside it; the composer renders progress straight off it.
  const attachments = useMemo(() => createAuraAttachmentAdapter({ threadId }), [threadId]);
  // Which detached video jobs this thread has collected: a job's "arriving" frame is dropped
  // once its clip has been fetched, so the clip below it is the only copy on screen.
  const collectedJobs = useMemo(() => collectedJobIds(messages), [messages]);
  const skills = useComposerSkills();
  const compaction = useThreadCompaction(threadId, messages);
  const reasoningCaps = useReasoningCapabilities();
  const conversation = useConversation(threadId).data;
  useConversationTitle(
    threadId,
    conversation?.TitleSet === false && messages.some((message) => message.role === 'user'),
  );
  const hydratedEffort = conversation?.ReasoningEffort;
  /** RS-07 §4.2: a set live_run_id means a detached run is in flight for this thread. */
  const liveRunId = conversation?.live_run_id;
  const steer = useSteerSend({ threadId, liveRunId, activeRunIdRef, isRunningRef, setMessages });
  const elicitations = useThreadElicitations(threadId, isRunning, liveRunId);
  const { effort, setEffort } = useReasoningEffort(
    threadId,
    hydratedEffort,
    reasoningCaps.levels,
    reasoningCaps.settled,
  );
  // assistant-ui publishes adapter callbacks in a passive effect; an older onNew callback must
  // still observe a selection committed by the current render.
  const effortRef = useRef(effort);
  const elicitationRef = useRef({ threadId, onSignal: elicitations.onSignal });
  useLayoutEffect(() => {
    effortRef.current = effort;
    elicitationRef.current = { threadId, onSignal: elicitations.onSignal };
  }, [effort, threadId, elicitations.onSignal]);

  const invalidateRuntimeReads = useCallback(
    (id = threadId) => {
      // A run's end is when a call the person approved has finished or failed: the Activity panel
      // reads that now, not at its next poll.
      void queryClient.invalidateQueries({ queryKey: [ACTIVITY_KEY] });
      if (id.length === 0) return;
      void queryClient.invalidateQueries({ queryKey: [CONVERSATION_KEY, id] });
      void queryClient.invalidateQueries({ queryKey: [CONVERSATION_ROT_EVENTS_KEY, id] });
    },
    [queryClient, threadId],
  );
  useWorkerReportRefresh({
    threadId,
    isRunning,
    historyRequestRef,
    setMessages,
    onCoordinatorRun: invalidateRuntimeReads,
  });

  const onNew = useCallback(
    async (message: AppendMessage) => {
      historyRequestRef.current += 1;
      historyAbortRef.current?.abort();
      historyAbortRef.current = null;
      // The '/'-command is part of the message the operator typed, so the skill is read
      // back out of it here rather than held in a separate pinned-chip state.
      const { skill, command, text } = resolveSlashSubmission(appendMessageText(message), skills);
      const documentScope = resolveGarageMentions(text);
      // A command is not a message. The menu normally executes it on selection, but the
      // text can reach a send whole — typed out, menu dismissed — and a '/compact' that
      // silently became a question to the agent would be the worst of both.
      if (command !== null) {
        compaction.runCommand(command);
        return;
      }
      // D-10: a live run for this thread means this submit redirects it instead of starting a
      // new one. Gated on NO attachments — the steer route is text-only (internal/steer.Push),
      // so a file attached while live still falls through to the normal (and still-locked) path
      // rather than silently dropping it.
      if ((message.attachments?.length ?? 0) === 0 && (await steer.trySend(text))) return;
      // The runtime only hands over attachments it has already sent (adapter.send ran), so
      // there is no separate "is anything still uploading" gate to consult here.
      // The attachment id is the adapter's stable client id, so the ASSET id the run
      // envelope needs comes from the adapter's map rather than from the attachment itself.
      const readyAttachments = (message.attachments ?? []).flatMap((a) => {
        const asset = attachments.assetFor(a.id);
        return asset === undefined ? [] : [asset];
      });
      const readyAttachmentIds = readyAttachments.map((asset) => asset.id);
      // The run continues the branch on screen, whichever it is (spec 2026-10-27, D2).
      const parentSeq = leafSeqOf(messagesRef.current.find((m) => m.id === message.parentId));
      const user = userMessage(text, readyAttachments);
      let assistantIndex = -1;
      setMessages((prev) => {
        assistantIndex = prev.length + 1;
        return [...prev, user];
      });
      isRunningRef.current = true;
      runGenerationRef.current += 1;
      setIsRunning(true);

      const controller = new AbortController();
      abortRef.current = controller;
      let runThreadId = threadId;
      usageThreadRef.current = runThreadId;
      setRunThreadId(runThreadId);
      const usageRunId = usageLifecycle.start();
      try {
        if (runThreadId.length === 0 && onEnsureThread !== undefined) {
          runThreadId = await onEnsureThread(text);
          usageThreadRef.current = runThreadId;
          setRunThreadId(runThreadId);
        }
        if (controller.signal.aborted) return;
        if (runThreadId.length === 0) {
          const failure = assistantErrorMessage(t('chat.error.createConversation'));
          setMessages((prev) => placeAssistant(prev, assistantIndex, failure));
          return;
        }
        if (!(await prepareUsageBaseline(runThreadId, usageRunId, controller.signal))) return;
        await streamRunResilient({
          threadId: runThreadId,
          userText: text,
          attachmentIds: readyAttachmentIds,
          ...(skill !== null ? { skill } : {}),
          ...(documentScope.length > 0 ? { documentScope } : {}),
          effort: effortRef.current,
          ...(parentSeq !== undefined ? { parentSeq } : {}),
          signal: controller.signal,
          connectionLostNote: t('chat.error.connectionLost'),
          onRunId: (runId) => {
            activeRunIdRef.current = runId;
          },
          onSnapshotReplace: setMessages,
          ...(onArtifact !== undefined ? { onArtifact } : {}),
          onSteer: steer.onFrame,
          onElicitation: (signal) => {
            if (!controller.signal.aborted && elicitationRef.current.threadId === runThreadId)
              elicitationRef.current.onSignal(signal);
          },
          onUpdate: (assistant, usage) => {
            usageLifecycle.update(usageRunId, usage);
            setMessages((prev) => placeTurn(prev, assistantIndex, assistant, true));
          },
        });
      } catch (err) {
        if (!isAbortError(err)) {
          const failure = assistantErrorMessage(t('chat.error.stream'));
          setMessages((prev) => placeAssistant(prev, assistantIndex, failure));
        }
      } finally {
        usageLifecycle.settle(usageRunId);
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
      onEnsureThread,
      usageLifecycle,
      onArtifact,
      invalidateRuntimeReads,
      t,
      attachments,
      skills,
      prepareUsageBaseline,
      compaction,
      steer,
    ],
  );

  const onCancel = useCallback(() => {
    abortRef.current?.abort();
    setMessages(stopRunning);
    const runId = activeRunIdRef.current;
    activeRunIdRef.current = null;
    if (runId !== null) {
      // §4.4: with run-detach on, abort only detaches this viewer — the cancel
      // POST is what actually stops the agent. Fire-and-forget; the composer is
      // already released, so a failure is only logged (the run stays bounded by
      // the server's Budget/wallclock caps either way).
      void cancelRun(runId).catch((err: unknown) => {
        console.error('aura: run cancel failed', err);
      });
    }
    return Promise.resolve();
  }, []);

  useEffect(
    () => () => {
      const controller = abortRef.current;
      abortRef.current = null;
      controller?.abort();
    },
    [],
  );

  const { historyReadiness, afterAnswer } = useThreadHistory({
    threadId,
    runtimeRef,
    usageThreadRef,
    isRunningRef,
    abortRef,
    activeRunIdRef,
    historyRequestRef,
    historyAbortRef,
    setIsRunning,
    setMessages,
    usageLifecycle,
    loadErrorText: t('chat.error.loadHistory'),
  });

  // Attachment-chip actions live in ./ExternalStoreChat_assets (600-LOC split).
  const { handleAssetRetry, handleAssetPromote } = useAssetActions(setMessages);

  const { foldReRun, foldAppendedStream, foldResumeRun } = useStreamFolds({
    threadId,
    historyRequestRef,
    runGenerationRef,
    historyAbortRef,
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
    onArtifact,
    onElicitation: elicitations.onSignal,
    streamErrorText: t('chat.error.stream'),
  });

  const resumeRun = useCallback(async () => {
    if (threadId.length === 0) return;
    await foldResumeRun(threadId);
  }, [foldResumeRun, threadId]);

  useLiveRunAttach({
    threadId,
    liveRunId,
    historyReadiness,
    isRunningRef,
    activeRunIdRef,
    runGenerationRef,
    foldAppendedStream,
    setMessages,
    onArtifact,
    onSteer: steer.onFrame,
    onElicitation: elicitations.onSignal,
    onElicitationSnapshot: elicitations.onSnapshot,
  });

  const threadApprovals = useThreadApprovals(threadId, resumeRun, dispatchApprovalFocus);
  const messageDrafts = useThreadMessageDrafts(threadId, isRunning, foldResumeRun, afterAnswer);
  const isLoadOfThread = historyReadiness.threadId === threadId;
  const historyReady = isLoadOfThread && historyReadiness.status === 'ready';
  // The cards wait for it: it orders the calls, and an answer needs a thread to change.
  const historySettled = isLoadOfThread && historyReadiness.status !== 'loading';
  const approvalGroup = useApprovalGroup(
    historySettled ? threadApprovals.approvals : NO_APPROVALS,
    toolCallIdsInOrder(messages),
  );
  const answers: ThreadLifecycle = {
    onResolutionStarted: threadApprovals.onResolutionStarted,
    onResolutionFailed: threadApprovals.onResolutionFailed,
    onResolved: (resolution) =>
      afterAnswer(resolution.approval.conversation_id, () => {
        setMessages((prev) => settleApproval(prev, resolution));
        return threadApprovals.onResolved(resolution);
      }),
  };
  usePublishOpenThread(threadId, answers, approvalGroup.decidedOutside);
  const leadCard = leadCardId(
    messageDrafts.drafts,
    threadApprovals.approvals,
    approvalGroup.group,
    elicitations.items,
  );
  // A draft awaiting review locks the composer as an approval does, so it is one.
  const approvalPending = threadApprovals.isPending || messageDrafts.isPending;
  const questionPending = elicitations.items.some(isPendingQuestion);
  usePublishChatActivity({
    threadId,
    running: isRunning,
    runThreadId,
    approvalPending,
    questionPending,
    lastTurnFailed: endsInError(messages),
    lastTurnParked: endsParked(messages),
  });
  const requestApprovalFocus = useApprovalFocus(
    threadId,
    threadApprovals.isPending,
    isRunning,
    composerInput,
    approvalGroup.group.lines.some(waits) ? approvalGroup.group.open : undefined,
  );
  useLayoutEffect(() => {
    approvalFocusRef.current = requestApprovalFocus;
    return () => {
      if (approvalFocusRef.current === requestApprovalFocus) {
        approvalFocusRef.current = () => undefined;
      }
    };
  }, [requestApprovalFocus]);

  // The D-09 branch-edit callbacks (onEdit/onReload) live in ./ExternalStoreChat_branches
  // (600-LOC split); the stream fold stays here.
  const workOpen = useThreadWorkOpen(threadId);
  const { onEdit, onReload } = useBranchEdits({
    threadId,
    messages,
    foldReRun,
    onFork: workOpen.clear,
  });

  // 25-07: edit/regenerate + branch nav ride this runtime; onEdit/onReload fork sibling
  // branches the runtime models from setMessages so BranchPicker navigates them.
  // Voice (37C-05): caps-gated speech + dictation adapters attach here (undefined ⇒ native
  // degrade); useVoiceRuntime revokes the speech adapter URLs via dispose() on unmount.
  const voiceAdapters = useVoiceRuntime();
  const runtime = useExternalStoreRuntime<ThreadMessageLike>({
    messages,
    isRunning,
    convertMessage: (m) => m,
    // A branch switch and an import hand back the host messages of the branch on screen. A
    // switch is the operator's, like a send: a history read already in flight, such as the
    // refresh after a run, no longer owns the list.
    setMessages: (next) => {
      historyRequestRef.current += 1;
      setMessages([...next]);
    },
    onImport: (imported) => {
      setMessages(hostMessages(imported));
    },
    onNew,
    onEdit,
    onReload,
    onCancel,
    adapters: { ...voiceAdapters, attachments },
  });
  useLayoutEffect(() => {
    runtimeRef.current = runtime;
  }, [runtime]);

  return (
    <AssistantRuntimeProvider runtime={runtime}>
      <WorkOpenContext value={workOpen}>
        <AutoSpeak />
        {/* The hands-free overlay lives INSIDE the runtime provider because it sends its
          transcripts through this thread's composer — a spoken turn is a text turn. */}
        <VoiceOverlay />
        <CollectedJobsContext.Provider value={collectedJobs}>
          <ToolCallReceiptsProvider receipts={elicitations.receipts}>
            <ThreadPrimitive.Root className="flex h-full min-h-0 flex-col overflow-hidden">
              {/* relative: the tool rows' sr-only status words are position:absolute, and with no
                positioned ancestor here they escaped this scroller into the workspace's
                overflow-hidden wrapper, which the browser then scrolled when a card closed,
                lifting the composer off the bottom (lab VM, 2026-11-27). */}
              <ThreadViewport
                className="relative min-h-0 flex-1 overflow-y-auto overscroll-contain px-3 py-4 sm:px-4 [&>*+*]:mt-4"
                openAt={openAt?.threadId === threadId ? openAt : undefined}
                messages={messages}
                historyReady={historyReady}
                leadCard={leadCard}
              >
                <AuiIf condition={(s) => s.thread.isEmpty}>
                  <div className="grid h-full place-items-center py-8 text-center">
                    <div className="flex flex-col items-center gap-3 px-6">
                      <h2 className="font-display text-4xl font-medium text-text sm:text-5xl">
                        {t('chat.empty.thread.heading')}
                      </h2>
                      <p className="max-w-sm text-sm text-text-muted">
                        {t('chat.empty.thread.body')}
                      </p>
                      {historyReady ? (
                        <EmptyThreadStarters onRequestDraftPrompt={onRequestDraftPrompt} />
                      ) : null}
                    </div>
                  </div>
                </AuiIf>

                <ThreadPrimitive.Messages>
                  {({ message }) => (
                    <>
                      {message.role === 'user' ? (
                        <UserMessage
                          onAssetRetry={handleAssetRetry}
                          onAssetPromote={handleAssetPromote}
                        />
                      ) : (
                        <AssistantMessage conversationId={threadId} />
                      )}
                      {/* The marker belongs BETWEEN two turns, so it is drawn after the last
                      message the summary speaks for rather than as a message of its own —
                      a synthetic entry in the list would be one the runtime could branch
                      from, edit, or hand to a re-run. */}
                      {message.id === compaction.anchorId ? (
                        <CompactionMarker
                          state={compaction.state}
                          reveal={compaction.reveal}
                          onRevealed={compaction.revealed}
                        />
                      ) : null}
                    </>
                  )}
                </ThreadPrimitive.Messages>

                {historySettled ? (
                  <ThreadApprovalCards
                    approvals={threadApprovals.approvals}
                    approvalGroup={approvalGroup}
                    messageDrafts={messageDrafts}
                    elicitations={elicitations.items}
                    leadCard={leadCard}
                    isStreaming={isRunning}
                    {...answers}
                  />
                ) : null}
              </ThreadViewport>

              <CompactionStatus
                running={compaction.running}
                failure={compaction.failure}
                onDismiss={compaction.dismissFailure}
              />

              {/* D-10: a live detached run no longer blocks Send — this hint just orients the
              operator toward the redirect control Composer now renders. */}
              {liveRunId !== undefined && liveRunId.length > 0 ? (
                <p
                  role="status"
                  className="px-3 py-1 text-[0.75rem] text-text-muted max-md:sr-only sm:px-4"
                >
                  {t('chat.liveRun.hint')}
                </p>
              ) : null}
              <SteerNotice notice={steer.notice} refusal={steer.refusal} />
              <NotifyOffer
                waiting={approvalPending || questionPending}
                unsettled={
                  isRunning ||
                  !historySettled ||
                  threadApprovals.isLoading ||
                  messageDrafts.isLoading
                }
                onLeft={() => composerInputRef.current?.focus()}
              />

              <Composer
                inputRef={composerInputRef}
                onInputAvailable={setComposerInput}
                approvalLocked={threadApprovals.isPending || messageDrafts.isPending}
                sendBlocked={false} // D-10: a live run redirects (steerAvailable) instead of blocking.
                steerAvailable
                onSteerSubmit={(steerText) =>
                  void steer.trySend(steerText).then((steered) => {
                    if (!steered) runtime.thread.append(steerText);
                  })
                }
                returnedDraft={steer.refusal}
                draftPrompt={draftPrompt}
                onDraftPromptConsumed={onDraftPromptConsumed}
                skills={skills}
                onCommand={compaction.runCommand}
                effort={effort}
                effortLevels={reasoningCaps.levels}
                onEffortChange={setEffort}
              />
            </ThreadPrimitive.Root>
          </ToolCallReceiptsProvider>
        </CollectedJobsContext.Provider>
      </WorkOpenContext>
    </AssistantRuntimeProvider>
  );
}
