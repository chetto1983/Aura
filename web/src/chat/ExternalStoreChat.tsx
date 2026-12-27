import { useCallback, useMemo, useEffect, useLayoutEffect, useRef, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { useQueryClient } from '@tanstack/react-query';
import {
  AssistantRuntimeProvider,
  AuiIf,
  ThreadPrimitive,
  useExternalStoreRuntime,
  type ThreadMessageLike,
} from '@assistant-ui/react';
import { ACTIVITY_KEY } from '../activity/activityApi';
import { ChatWait } from '../shell/MainChatWait';
import { useConversationTitle } from '../conversations/useConversationTitle';
import {
  CONVERSATION_KEY,
  CONVERSATION_ROT_EVENTS_KEY,
  CONVERSATIONS_KEY,
  seeConversation,
  useConversation,
} from '../conversations/useConversations';
import { ThreadApprovalCards } from '../approvals/ThreadApprovalCards';
import { ToolCallReceiptsProvider } from '../questions/ToolCallReceipts';
import { useThreadElicitations } from '../questions/useThreadElicitations';
import { Composer } from './Composer';
import { MomentLine } from './MomentLine';
import { MoreMessages } from './MoreMessages';
import { EmptyChat } from './proposals/Proposals';
import { createAuraAttachmentAdapter } from './attachments/auraAttachmentAdapter';
import { useComposerSkills } from './composer/useComposerSkills';
import { CompactionMarker } from './compaction/CompactionMarker';
import { CompactionStatus } from './compaction/CompactionStatus';
import { useThreadCompaction } from './compaction/useThreadCompaction';
import { useReasoningCapabilities } from './composer/useReasoningCapabilities';
import { useReasoningEffort } from './composer/useReasoningEffort';
import { CollectedJobsContext } from './generation/collectedJobsContext';
import { collectedJobIds } from './generation/generationState';
import { AssistantMessage, UserMessage } from './ExternalStoreChat_messages';
import { usePublishChatActivity } from './presence/chatActivity';
import { endsInError, endsParked } from './ExternalStoreChat_folds';
import { useThreadAnswers } from './ExternalStoreChat_answers';
import { useAssetActions } from './ExternalStoreChat_assets';
import { useStreamFolds } from './ExternalStoreChat_streams';
import { useBranchEdits } from './ExternalStoreChat_branches';
import { useThreadHistory } from './ExternalStoreChat_history';
import { useHistoryParts } from './useHistoryParts';
import { useThreadWorkOpen, WorkOpenContext } from './workOpen';
import { hostMessages } from './ExternalStoreChat_tree';
import { useLiveRunAttach } from './ExternalStoreChat_liveRun';
import { useSend } from './ExternalStoreChat_send';
import { useSteerSend } from './ExternalStoreChat_steer';
import { useStop } from './ExternalStoreChat_stop';
import { ThreadViewport } from './ExternalStoreChat_viewport';
import { SteerNotice } from './SteerNotice';
import { StopNotice } from './StopNotice';
import { NotifyOffer } from './NotifyOffer';
import { useRunUsageLifecycle } from './runUsage';
import { useRunUsageBaseline } from './useRunUsageBaseline';
import type { ExternalStoreChatProps } from './ExternalStoreChat_props';
export type { ExternalStoreChatProps } from './ExternalStoreChat_props';
import { AutoSpeak } from './voice/AutoSpeak';
import { VoiceOverlay } from './voice/VoiceOverlay';
import { useVoiceRuntime } from './voice/useVoiceRuntime';
import { useWorkerReportRefresh } from './workers/useWorkerReportRefresh';
import { useWrittenElsewhere } from './useWrittenElsewhere';

const ignoreDraftPrompt = () => undefined;

export function ExternalStoreChat({
  threadId,
  mainChat = false,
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
  /** The main chat has no branches: no edit, no other answer, no arrows. */
  const oneLine = mainChat !== false;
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
  const historySeqRef = useRef(0);
  const runGenerationRef = useRef(0);
  const isRunningRef = useRef(false);
  /** The live runId of the stream this tab drives/watches — the §4.4 cancel key. */
  const activeRunIdRef = useRef<string | null>(null);
  const goesOnRef = useRef<AbortController | null>(null);
  const usageThreadRef = useRef<string | null>(null);
  const madeThreadRef = useRef<string | null>(null);
  const usageLifecycle = useRunUsageLifecycle(onUsage, allocateUsageRunId);
  const prepareUsageBaseline = useRunUsageBaseline(onUsageBaseline);
  const composerInputRef = useRef<HTMLTextAreaElement | null>(null);
  const [composerInput, setComposerInput] = useState<HTMLTextAreaElement | null>(null);
  const attachments = useMemo(() => createAuraAttachmentAdapter({ threadId }), [threadId]);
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
      // reads that now, not at its next poll. So does the list, where the chat goes to the top.
      void queryClient.invalidateQueries({ queryKey: [ACTIVITY_KEY] });
      void queryClient.invalidateQueries({ queryKey: [CONVERSATIONS_KEY] });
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
    historySeqRef,
    setMessages,
    onCoordinatorRun: invalidateRuntimeReads,
  });

  useEffect(
    () => () => {
      const controller = abortRef.current;
      abortRef.current = null;
      controller?.abort();
    },
    [],
  );

  const history = useThreadHistory({
    threadId,
    mainChat,
    runtimeRef,
    usageThreadRef,
    madeThreadRef,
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

  const { foldReRun, foldAppendedStream, foldResumeRun } = useStreamFolds({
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
    onElicitation: elicitations.onSignal,
    streamErrorText: t('chat.error.stream'),
    connectionLostText: t('chat.error.connectionLost'),
  });

  const stop = useStop({
    threadId,
    abortRef,
    activeRunIdRef,
    goesOnRef,
    usageThreadRef,
    setMessages,
    foldResumeRun,
    afterAnswer: history.afterAnswer,
    invalidateRuntimeReads,
  });
  const stopping = stop.state.request === 'asking';

  const onNew = useSend({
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
    runCommand: compaction.runCommand,
    steer,
    forgetStop: stop.dismiss,
    streamErrorText: t('chat.error.stream'),
    connectionLostText: t('chat.error.connectionLost'),
    createErrorText: t('chat.error.createConversation'),
  });

  useLiveRunAttach({
    threadId,
    liveRunId,
    historyReadiness: history.historyReadiness,
    isRunningRef,
    activeRunIdRef,
    runGenerationRef,
    stop: stop.state.request,
    foldAppendedStream,
    setMessages,
    onArtifact,
    onSteer: steer.onFrame,
    onElicitation: elicitations.onSignal,
    onElicitationSnapshot: elicitations.onSnapshot,
  });

  const {
    threadApprovals,
    messageDrafts,
    approvalGroup,
    answers,
    leadCard,
    historyReady,
    historySettled,
    approvalPending,
    turnWaiting,
    questionPending,
  } = useThreadAnswers({
    threadId,
    messages,
    setMessages,
    isRunning,
    history,
    elicitations: elicitations.items,
    composerInput,
    stop,
  });
  const hit = openAt?.threadId === threadId ? openAt : undefined;
  const parts = useHistoryParts({
    threadId,
    ready: historySettled,
    hit,
    isRunning,
    isRunningRef,
    end: messages,
    historyRequestRef,
    historySeqRef,
    setMessages,
  });
  // A run and its cards belong to the end of the chat, which is not on screen beside the past.
  const atEnd = parts.past === undefined;
  const onScreen = parts.past ?? messages;
  // Which detached video jobs this thread has collected: a job's "arriving" frame is dropped
  // once its clip has been fetched, so the clip below it is the only copy on screen.
  const collectedJobs = useMemo(() => collectedJobIds(onScreen), [onScreen]);
  // Attachment-chip actions live in ./ExternalStoreChat_assets (600-LOC split).
  const { handleAssetRetry, handleAssetPromote } = useAssetActions(parts.setAll);
  const onShown = useCallback(
    (seq: number) => seeConversation(queryClient, threadId, seq),
    [queryClient, threadId],
  );
  useWrittenElsewhere({
    threadId,
    loaded: historySettled,
    busy: isRunning || stop.state.going > 0 || !atEnd || parts.reaching,
    messages,
    historySeqRef,
    historyRequestRef,
    setMessages,
    onShown,
  });
  const pressStop = () => {
    stop.press(approvalGroup);
  };
  const holdsAnswer = stop.state.going > 0 || (stop.state.held && turnWaiting);
  usePublishChatActivity({
    threadId,
    running: isRunning,
    runThreadId,
    approvalPending,
    questionPending,
    lastTurnFailed: endsInError(messages),
    lastTurnParked: endsParked(messages),
  });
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
    messages: onScreen,
    isRunning: isRunning && atEnd,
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
    onNew: (message) => {
      parts.toEnd();
      return onNew(message);
    },
    ...(oneLine ? {} : { onEdit, onReload }),
    onCancel: () => {
      pressStop();
      return Promise.resolve();
    },
    adapters: { ...voiceAdapters, attachments },
  });
  useLayoutEffect(() => {
    runtimeRef.current = runtime;
  }, [runtime]);

  return (
    <AssistantRuntimeProvider runtime={runtime}>
      <WorkOpenContext value={workOpen}>
        {atEnd ? <AutoSpeak /> : null}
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
                className="relative min-h-0 flex-1 overflow-y-auto overscroll-contain px-3 py-4 sm:px-4 md:px-[max(1rem,calc(50%-21.25rem))] [&>*+*]:mt-4"
                openAt={parts.openAt}
                messages={onScreen}
                historyReady={historyReady && !parts.reaching}
                leadCard={leadCard}
                cameToRun={parts.cameToRun}
                onToEnd={parts.toEnd}
                onBackToLatest={atEnd ? undefined : parts.backToLatest}
              >
                <AuiIf condition={(s) => s.thread.isEmpty}>
                  {oneLine && !historySettled ? (
                    <ChatWait />
                  ) : (
                    <EmptyChat
                      threadId={threadId}
                      // The runtime's isEmpty lags the history by a commit, and a mount counts.
                      historyReady={historyReady && messages.length === 0}
                      onStart={(words) => {
                        runtime.thread.append(words);
                      }}
                      onRequestDraftPrompt={onRequestDraftPrompt}
                      onNoneLeft={() => composerInputRef.current?.focus()}
                    />
                  )}
                </AuiIf>

                <MoreMessages side="earlier" {...parts.earlier} />

                <ThreadPrimitive.Messages>
                  {({ message }) => (
                    <>
                      <MomentLine />
                      {message.role === 'user' ? (
                        <UserMessage
                          oneLine={oneLine}
                          onAssetRetry={handleAssetRetry}
                          onAssetPromote={handleAssetPromote}
                        />
                      ) : (
                        <AssistantMessage
                          conversationId={threadId}
                          oneLine={oneLine}
                          atEnd={atEnd}
                        />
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

                <MoreMessages side="later" {...parts.later} />

                {historySettled && atEnd ? (
                  <ThreadApprovalCards
                    approvals={threadApprovals.approvals}
                    approvalGroup={approvalGroup}
                    messageDrafts={messageDrafts}
                    elicitations={elicitations.items}
                    leadCard={leadCard}
                    isStreaming={isRunning}
                    stop={stop.state.request}
                    {...answers}
                  />
                ) : null}
              </ThreadViewport>

              <div className="md:px-[max(0px,calc(50%-22.25rem))]">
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
                <StopNotice
                  failed={stop.state.request === 'failed'}
                  onAgain={pressStop}
                  onDismiss={stop.dismiss}
                />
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
                  approvalLocked={approvalPending}
                  sendBlocked={false} // D-10: a live run redirects (steerAvailable) instead of blocking.
                  steerAvailable
                  stop={
                    stopping || holdsAnswer ? { busy: stopping, onPress: pressStop } : undefined
                  }
                  onSteerSubmit={(steerText) => {
                    parts.toEnd();
                    void steer.trySend(steerText).then((steered) => {
                      if (!steered) runtime.thread.append(steerText);
                    });
                  }}
                  returnedDraft={steer.refusal}
                  draftPrompt={draftPrompt}
                  onDraftPromptConsumed={onDraftPromptConsumed}
                  skills={skills}
                  onCommand={compaction.runCommand}
                  effort={effort}
                  effortLevels={reasoningCaps.levels}
                  onEffortChange={setEffort}
                />
              </div>
            </ThreadPrimitive.Root>
          </ToolCallReceiptsProvider>
        </CollectedJobsContext.Provider>
      </WorkOpenContext>
    </AssistantRuntimeProvider>
  );
}
