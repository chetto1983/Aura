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
import { ChatNearlyFull } from './ChatNearlyFull';
import { Composer } from './Composer';
import { MomentLine } from './MomentLine';
import { MoreMessages } from './MoreMessages';
import { Offers } from './proposals/Offers';
import { createAuraAttachmentAdapter } from './attachments/auraAttachmentAdapter';
import { ClearLine } from './clear/ClearLine';
import { ClearStatus } from './clear/ClearStatus';
import { useThreadClear } from './clear/useThreadClear';
import { useWhenOver } from './useWhenOver';
import { CLEAR_COMMAND } from './composer/commands';
import { resolveSlashSubmission } from './composer/skillTrigger';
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
import { clearAnchorId, compactionAnchorId } from './messageSeq';
import type { ExternalStoreChatProps } from './ExternalStoreChat_props';
export type { ExternalStoreChatProps } from './ExternalStoreChat_props';
import { HandBack } from './browser/HandBack';
import { AutoSpeak } from './voice/AutoSpeak';
import { VoiceOverlay } from './voice/VoiceOverlay';
import { useVoiceRuntime } from './voice/useVoiceRuntime';
import { useRunRefresh } from './useRunRefresh';
import { useWrittenElsewhere } from './useWrittenElsewhere';

const ignoreDraftPrompt = () => undefined;

export function ExternalStoreChat({
  threadId,
  mainChat = false,
  onEnsureThread,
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
  const runThreadRef = useRef<string | null>(null);
  const madeThreadRef = useRef<string | null>(null);
  const composerInputRef = useRef<HTMLTextAreaElement | null>(null);
  const [composerInput, setComposerInput] = useState<HTMLTextAreaElement | null>(null);
  const attachments = useMemo(() => createAuraAttachmentAdapter({ threadId }), [threadId]);
  const skills = useComposerSkills();
  const compaction = useThreadCompaction(threadId, messages);
  const clear = useThreadClear(threadId, isRunning);
  const { run: runClear, dismiss: dismissClear, cardAnswered } = clear;
  const { runCommand: runCompaction, dismissFailure: dismissCompaction } = compaction;
  /** Why the last command did not happen is old news once the person does something else. */
  const forgetRefusals = useCallback(() => {
    dismissClear();
    dismissCompaction();
  }, [dismissClear, dismissCompaction]);
  const runCommand = useCallback(
    (name: string) => {
      forgetRefusals();
      if (name === CLEAR_COMMAND) runClear();
      else runCompaction(name);
    },
    [forgetRefusals, runClear, runCompaction],
  );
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
      // The page may attach to a run after the frame that tells of its file (useRunSignals).
      void queryClient.invalidateQueries({ queryKey: ['assets', id] });
    },
    [queryClient, threadId],
  );
  useRunRefresh({
    threadId,
    isRunning,
    historyRequestRef,
    historySeqRef,
    setMessages,
    onRun: invalidateRuntimeReads,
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
    runThreadRef,
    madeThreadRef,
    isRunningRef,
    abortRef,
    activeRunIdRef,
    historyRequestRef,
    historyAbortRef,
    setIsRunning,
    setMessages,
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
    runThreadRef,
    setIsRunning,
    setRunThreadId,
    setMessages,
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
    runThreadRef,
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
    runThreadRef,
    setIsRunning,
    setRunThreadId,
    setMessages,
    invalidateRuntimeReads,
    queryClient,
    onEnsureThread,
    onArtifact,
    attachments,
    skills,
    runCommand,
    forgetRefusals,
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
  useWhenOver(isRunning || liveRunId !== undefined, steer.dismissNotice);
  useWhenOver(approvalPending || questionPending, cardAnswered);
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
  const clearAnchor = useMemo(
    () => clearAnchorId(onScreen, clear.clearedSeq, atEnd),
    [onScreen, clear.clearedSeq, atEnd],
  );
  // The summary's line goes by what is on screen, as the clear's does.
  const summaryAnchor = useMemo(
    () => compactionAnchorId(onScreen, compaction.state.made_at_seq, atEnd),
    [onScreen, compaction.state.made_at_seq, atEnd],
  );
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
    onLook: clear.onLook,
  });
  const pressStop = () => {
    stop.press(approvalGroup);
  };
  const holdsAnswer = stop.state.going > 0 || (stop.state.held && turnWaiting);
  /** The chat takes no message now. */
  const takesNone = approvalPending || stopping || holdsAnswer;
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
                input={composerInput}
              >
                {oneLine && !historySettled ? (
                  <AuiIf condition={(s) => s.thread.isEmpty}>
                    <ChatWait />
                  </AuiIf>
                ) : null}

                <MoreMessages side="earlier" {...parts.earlier} />

                <ThreadPrimitive.Messages>
                  {({ message }) => (
                    <>
                      <MomentLine first={!parts.earlier.there} />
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
                          locked={takesNone || isRunning}
                        />
                      )}
                      {/* The marker belongs BETWEEN two turns, so it is drawn after the last
                      message the summary speaks for rather than as a message of its own —
                      a synthetic entry in the list would be one the runtime could branch
                      from, edit, or hand to a re-run. */}
                      {message.id === summaryAnchor ? (
                        <CompactionMarker
                          state={compaction.state}
                          reveal={compaction.reveal}
                          onRevealed={compaction.revealed}
                        />
                      ) : null}
                      {message.id === clearAnchor ? <ClearLine reveal={clear.done} /> : null}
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

                {mainChat === true ? (
                  <Offers
                    threadId={threadId}
                    shown={historySettled && atEnd}
                    messages={messages}
                    locked={takesNone}
                    onRequestDraftPrompt={onRequestDraftPrompt}
                    onFocusBox={() => composerInputRef.current?.focus()}
                  />
                ) : null}
              </ThreadViewport>

              <div className="md:px-[max(0px,calc(50%-22.25rem))]">
                <ChatNearlyFull threadId={threadId} />
                <CompactionStatus
                  running={compaction.running}
                  failure={compaction.failure}
                  onDismiss={compaction.dismissFailure}
                />
                <ClearStatus done={clear.done} failure={clear.failure} onDismiss={clear.dismiss} />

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
                    forgetRefusals();
                    steer.sent();
                    const { command } = resolveSlashSubmission(steerText, skills);
                    if (command !== null) {
                      runCommand(command);
                      return;
                    }
                    void steer.trySend(steerText).then((steered) => {
                      if (steered) return;
                      steer.sendingOn();
                      runtime.thread.append(steerText);
                    });
                  }}
                  returnedDraft={steer.refusal}
                  draftPrompt={draftPrompt}
                  onDraftPromptConsumed={onDraftPromptConsumed}
                  skills={skills}
                  onCommand={(name) => {
                    parts.toEnd();
                    runCommand(name);
                  }}
                  effort={effort}
                  effortLevels={reasoningCaps.levels}
                  onEffortChange={setEffort}
                />
                <HandBack threadId={threadId} running={isRunning} messages={messages} />
              </div>
            </ThreadPrimitive.Root>
          </ToolCallReceiptsProvider>
        </CollectedJobsContext.Provider>
      </WorkOpenContext>
    </AssistantRuntimeProvider>
  );
}
