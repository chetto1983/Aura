import { useMemo } from 'react';
import { Square, Volume2 } from 'lucide-react';
import { useTranslation } from 'react-i18next';
import {
  ActionBarPrimitive,
  AuiIf,
  ComposerPrimitive,
  MessagePrimitive,
  useAuiState,
  type ThreadMessageLike,
  type ToolCallMessagePartComponent,
} from '@assistant-ui/react';
import { useCapabilities } from '../admin/useAdmin';
import { useVoiceMode } from './voice/voiceModeContext';
import { AttachmentCard } from './attachments/AttachmentCard';
import type { Asset } from './attachments/types';
import { trustedImageDisplays } from './artifacts/trustedImageCandidates';
import { PageChangesMessage } from './artifacts/pins/PageChangesMessage';
import { readPageChanges } from './artifacts/pins/readPageChanges';
import { TrustedImageGallery } from './artifacts/renderers/TrustedImageGallery';
import { BranchPicker } from './BranchPicker';
import { BrowserTurnCard } from './browser/BrowserTurnCard';
import { turnBrowser } from './browser/liveBrowserSession';
import { messageBudgetLimit } from './budgetLimit';
import { BudgetLimitNotice } from './BudgetLimitNotice';
import { DisplayRouter } from './displays/DisplayRouter';
import { isDisplayPayload, type DisplayPayload } from './displays/types';
import { hasAnswerText } from './ExternalStoreChat_folds';
import { messageInterruptedReason } from './interruptedRound';
import { InterruptedRoundNotice } from './InterruptedRoundNotice';
import { GenerationToolDisplay } from './generation/GenerationToolDisplay';
import { AnswerText } from './AnswerText';
import { MarkdownText } from './MarkdownText';
import { INLINE_DISPLAY_TYPES, isRecord, isSilentMessage, type WorkMessage } from './toolGrouping';
import { WorkParts } from './WorkParts';
import { turnWorked } from './workSummary';
import { backendSeqOf } from './messageSeq';
import { ScheduledTaskCard } from './displays/ScheduledTaskCard';
import { useScheduledCards } from './useScheduledCards';

// ExternalStoreChat_messages — the presentational message-render components split
// out of ExternalStoreChat.tsx (refactor-on-touch, CLAUDE.md 600-LOC cap). These
// are stateless renderers that read message/part state via assistant-ui hooks; they
// hold no runtime/stream state (that stays in ExternalStoreChat). The typed-display
// seam (ToolFallback → DisplayRouter) lives here.

interface UserMessageProps {
  /** The chat has no branches: nothing here makes one or moves between them. */
  readonly oneLine: boolean;
  readonly onAssetRetry: (assetID: string) => void;
  readonly onAssetPromote: (assetID: string) => void;
}

// Where the row stands and when it shows is the talk's own style (styles/talk.css).
const MESSAGE_ACTION_CLASS =
  'inline-flex min-h-[44px] min-w-[44px] items-center justify-center text-[0.75rem] text-text-muted outline-none hover:text-text focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-accent';
const MESSAGE_ACTION_ROW_CLASS = 'flex flex-wrap items-center';

function messageAttachments(message: ThreadMessageLike): readonly Asset[] {
  const metadata = message.metadata?.custom as { attachments?: readonly Asset[] } | undefined;
  return metadata?.attachments ?? [];
}

/** The changes asked in a page, when that is what the message is. */
function pageChanges(message: ThreadMessageLike) {
  const { content } = message;
  const only =
    typeof content === 'string' ? undefined : content.length === 1 ? content[0] : undefined;
  return only?.type === 'text' ? readPageChanges(only.text) : null;
}

export function UserMessage({ oneLine, onAssetRetry, onAssetPromote }: UserMessageProps) {
  const { t } = useTranslation();
  const message = useAuiState((s) => s.message) as ThreadMessageLike;
  const isLast = useAuiState((s) => s.message.isLast);
  const attachments = messageAttachments(message);
  const changes = pageChanges(message);
  return (
    <MessagePrimitive.Root
      data-message-role="user"
      data-last={isLast ? '' : undefined}
      // A touch focuses the message, which shows its actions. It is no tab stop: they are.
      tabIndex={-1}
      className="flex w-full min-w-0 flex-col items-end gap-1"
    >
      {/* Edit mode: a message-scoped composer whose Send fires onEdit (fork + re-run). */}
      <AuiIf condition={({ composer }) => composer.isEditing}>
        <ComposerPrimitive.Root className="flex w-full max-w-[80%] flex-col gap-2 rounded-[var(--radius-md)] border border-accent/40 bg-surface-2 px-3 py-2">
          <ComposerPrimitive.Input
            aria-label={t('chat.edit.label')}
            className="w-full resize-none bg-transparent text-sm text-text outline-none"
          />
          <div className="flex items-center justify-end gap-2">
            <ComposerPrimitive.Cancel
              aria-label={t('chat.edit.cancel')}
              className="text-[0.75rem] text-text-muted outline-none hover:text-text focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-accent"
            >
              {t('chat.edit.cancel')}
            </ComposerPrimitive.Cancel>
            <ComposerPrimitive.Send className="rounded-[var(--radius-sm)] bg-accent px-2 py-1 text-[0.75rem] font-medium text-on-accent outline-none focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-accent">
              {t('chat.edit.save')}
            </ComposerPrimitive.Send>
          </div>
        </ComposerPrimitive.Root>
      </AuiIf>

      {/* Normal view: the rendered user turn + the action bar. */}
      <AuiIf condition={({ composer }) => !composer.isEditing}>
        {/* A file sent with no words has no bubble to stand in. */}
        {changes !== null || hasAnswerText(message) ? (
          <div className="aura-bubble">
            {changes === null ? (
              <MessagePrimitive.Parts
                components={{
                  Text: () => (
                    <div className="whitespace-pre-wrap [overflow-wrap:anywhere] text-base leading-relaxed">
                      <MarkdownText />
                    </div>
                  ),
                }}
              />
            ) : (
              <PageChangesMessage {...changes} />
            )}
          </div>
        ) : null}
        {/* Edit a user turn → onEdit forks a branch + re-runs. Copy is the minimum verb. */}
        {attachments.length > 0 ? (
          <div className="flex min-w-0 max-w-[80%] flex-col items-end gap-2">
            {attachments.map((asset) => (
              <AttachmentCard
                key={asset.id}
                asset={asset}
                onRetry={onAssetRetry}
                onPromote={onAssetPromote}
              />
            ))}
          </div>
        ) : null}
        <ActionBarPrimitive.Root data-message-actions className={MESSAGE_ACTION_ROW_CLASS}>
          {/* An edit forks at the message's seq. Without one it is refused, and assistant-ui's
              edit composer has already closed and dropped the text by then (spec 2026-10-27,
              D15), so it is not offered. The changes to a page are text for the agent, with a
              selector for each part: not offered either. */}
          {!oneLine && backendSeqOf(message) !== undefined && changes === null ? (
            <ActionBarPrimitive.Edit
              aria-label={t('chat.action.edit')}
              data-required-touch-target
              className={MESSAGE_ACTION_CLASS}
            >
              {t('chat.action.edit')}
            </ActionBarPrimitive.Edit>
          ) : null}
          <ActionBarPrimitive.Copy
            aria-label={t('chat.action.copy')}
            data-required-touch-target
            className={MESSAGE_ACTION_CLASS}
          >
            {t('chat.action.copy')}
          </ActionBarPrimitive.Copy>
          {oneLine ? null : <BranchPicker />}
        </ActionBarPrimitive.Root>
      </AuiIf>
    </MessagePrimitive.Root>
  );
}

/** The machine-readable code cmd/aura/llm_client.go's creditExhaustedError marshals when a
 * zero-credit identity is refused BEFORE the model is called (CRED-05). The sentinel rides the
 * RUN_ERROR message, which sseAdapter_parts.toThreadMessage appends as a text part, so this is
 * a substring test over the turn's own parts rather than a status field. */
const CREDIT_EXHAUSTED_CODE = 'credit_exhausted';

function isCreditExhausted(message: ThreadMessageLike): boolean {
  if (typeof message.content === 'string') return message.content.includes(CREDIT_EXHAUSTED_CODE);
  return message.content.some(
    (part) =>
      part.type === 'text' &&
      typeof part.text === 'string' &&
      part.text.includes(CREDIT_EXHAUSTED_CODE),
  );
}

export function AssistantMessage({
  conversationId,
  oneLine,
  atEnd = true,
}: Pick<UserMessageProps, 'oneLine'> & {
  readonly conversationId: string;
  /** The last message on screen is the last of the chat. */
  readonly atEnd?: boolean;
}) {
  const { t } = useTranslation();
  const message = useAuiState((s) => s.message) as ThreadMessageLike;
  const isLast = useAuiState((s) => s.message.isLast);
  // Only the latest turn shows its browser card, under its last message: the server keeps one
  // viewer per session, and an older turn's would take the page from the current one.
  const turnMessages = useAuiState((s) => (atEnd && s.message.isLast ? s.thread.messages : null));
  const browser = useMemo(
    () => (turnMessages === null ? null : turnBrowser(turnMessages)),
    [turnMessages],
  );
  const { identityName } = useCapabilities();
  // A message whose work an earlier one draws, as history splits a turn, takes no room.
  const silent = useAuiState((s) =>
    isSilentMessage(s.thread.messages as unknown as readonly WorkMessage[], s.message.index),
  );
  const answered = hasAnswerText(message);
  const scheduled = useScheduledCards();
  const interrupted = messageInterruptedReason(message);
  const worked = useAuiState(
    (s) =>
      (interrupted !== undefined || s.message.status?.type === 'incomplete') &&
      turnWorked(s.thread.messages as unknown as readonly WorkMessage[], s.message.index),
  );
  return (
    <MessagePrimitive.Root
      data-message-role="assistant"
      data-last={isLast && atEnd ? '' : undefined}
      // After a stopped answer the next message keeps the space between two moments.
      data-stopped={interrupted === undefined ? undefined : ''}
      tabIndex={-1}
      className={
        silent && browser === null && scheduled.length === 0
          ? 'hidden'
          : 'flex w-full min-w-0 flex-col gap-1'
      }
    >
      <div data-message-content className="w-full min-w-0 space-y-1 overflow-x-auto">
        <WorkParts components={ANSWER_PARTS} />
      </div>
      {scheduled.map((task) => (
        <ScheduledTaskCard key={task.taskId} task={task} />
      ))}
      {browser !== null ? (
        <BrowserTurnCard browser={browser} conversationId={conversationId} />
      ) : null}
      {/* Amendment #188: a turn the loop budget cut says so under its answer. */}
      <BudgetLimitNotice limit={messageBudgetLimit(message)} />
      {/* Migration 0164: a round that ended with no answer says why, in the reader's language. */}
      <InterruptedRoundNotice reason={interrupted} worked={worked} />
      <MessagePrimitive.Error>
        {/* CRED-05's refusal lands here rather than as a new component: the slot already
            renders on every errored turn and until now held nothing, so an identity out of
            credit saw an empty red line. The copy carries NO balance figure — the only
            numbers available at refusal time are a duplicate of the ledger, which drifts, and
            the provider's counter, which lags 30-40s (M-07) and is therefore wrong at exactly
            the moment a human reads it. */}
        <p role="alert" className="text-sm text-danger">
          {isCreditExhausted(message) && identityName !== ''
            ? t('admin.credit.exhaustedRefusal', { name: identityName })
            : t(worked ? 'chat.interrupted.done' : 'admin.credit.turnErrorGeneric')}
        </p>
      </MessagePrimitive.Error>
      {/* Assistant action bar: Copy + Reload (regenerate). The feedback rating group is deferred;
          Reload forks an assistant-turn branch. Rendered ONLY on messages that
          carry a real answer (non-empty text part): tool-card-only and
          reasoning-only turns show no Copy/Regenerate/TTS (operator directive —
          the machinery rows are not copyable answers). An interrupted round has no answer
          to copy or read aloud, but keeps Regenerate, as any other turn. */}
      {answered || (interrupted !== undefined && !oneLine) ? (
        <ActionBarPrimitive.Root data-message-actions className={MESSAGE_ACTION_ROW_CLASS}>
          {answered ? (
            <ActionBarPrimitive.Copy
              aria-label={t('chat.action.copy')}
              data-required-touch-target
              className={MESSAGE_ACTION_CLASS}
            >
              {t('chat.action.copy')}
            </ActionBarPrimitive.Copy>
          ) : null}
          {/* A regenerate forks at this turn's seq too, and without one it does nothing (D15). */}
          {!oneLine && !isRecord(message) && backendSeqOf(message) !== undefined ? (
            <ActionBarPrimitive.Reload
              aria-label={t('chat.action.reload')}
              data-required-touch-target
              className={MESSAGE_ACTION_CLASS}
            >
              {t('chat.action.reload')}
            </ActionBarPrimitive.Reload>
          ) : null}
          {answered ? <AssistantSpeakerControl /> : null}
          {oneLine ? null : <BranchPicker />}
        </ActionBarPrimitive.Root>
      ) : null}
    </MessagePrimitive.Root>
  );
}

interface SpeakerSpeech {
  readonly status?: unknown;
}

// A truncated TTS response (the X-Aura-TTS-Truncated header, surfaced by the
// speechAdapter on the utterance + its status object) → the D-05 "message too long"
// hint. Reads the flag off the active speech state for THIS message: the stock runtime
// copies utterance.status into s.message.speech by reference, so a truncated flag stamped
// on the status rides through (top-level `truncated` is also honored for a custom bridge).
function speechIsTruncated(speech: SpeakerSpeech | null | undefined): boolean {
  if (speech == null) return false;
  const flagged = speech as { truncated?: unknown; status?: { truncated?: unknown } };
  return flagged.truncated === true || flagged.status?.truncated === true;
}

/**
 * AssistantSpeakerControl — the caps.tts-gated Speak/StopSpeaking pair (D-04) plus the
 * D-05 truncation hint, dropped into the assistant ActionBar next to Copy/Reload. It
 * renders NOTHING when TTS is unconfigured (useVoiceMode().caps.tts, WEBVOICE-03 degrade).
 * Speak shows while s.message.speech is null, StopSpeaking while this message is being
 * spoken; the runtime cancels any prior utterance so at most one message speaks at a time
 * (RESEARCH Landmine #6). The tooLong hint appears only while the active utterance is
 * truncated — this is what makes the X-Aura-TTS-Truncated header a visible element, not
 * dead code.
 */
export function AssistantSpeakerControl() {
  const { t } = useTranslation();
  const { caps } = useVoiceMode();
  // `s.message.speech` is the RESEARCH-endorsed speaker-state seam (Q2). Its upstream
  // "under active development" deprecation note is not a removal, so the suppression is
  // intentional — there is no non-deprecated substitute for the per-message speech state.
  // eslint-disable-next-line @typescript-eslint/no-deprecated
  const speech = useAuiState((s) => s.message.speech);
  if (!caps.tts) return null;
  return (
    <>
      {/* eslint-disable-next-line @typescript-eslint/no-deprecated */}
      <AuiIf condition={(s) => s.message.speech == null}>
        <ActionBarPrimitive.Speak
          aria-label={t('chat.action.speak')}
          data-required-touch-target
          className={MESSAGE_ACTION_CLASS}
        >
          <Volume2 aria-hidden="true" focusable="false" className="size-3.5" />
        </ActionBarPrimitive.Speak>
      </AuiIf>
      {/* eslint-disable-next-line @typescript-eslint/no-deprecated */}
      <AuiIf condition={(s) => s.message.speech != null}>
        <ActionBarPrimitive.StopSpeaking
          aria-label={t('chat.action.stopSpeaking')}
          data-required-touch-target
          className={MESSAGE_ACTION_CLASS}
        >
          <Square aria-hidden="true" focusable="false" className="size-3.5 fill-current" />
        </ActionBarPrimitive.StopSpeaking>
      </AuiIf>
      {speechIsTruncated(speech) ? (
        <span role="note" className="text-[0.75rem] italic text-text-faint">
          {t('chat.action.tooLong')}
        </span>
      ) : null}
    </>
  );
}

/**
 * The tools.Fallback render: the single seam where a tool turn becomes UI. It reads the custom
 * `display` payload off the stored message part (the sseAdapter attaches it by toolCallId, live or
 * on replay) via useAuiState — the external-store runtime passes our ThreadMessageLike part through
 * unchanged (convertMessage: identity), so the field survives.
 *
 * What is drawn in the thread comes first: a trusted inline display (a delivered image or clip is
 * local_artifact, and worker activity stays visible because a completed spawn call does not mean
 * its children finished), then the generation frame of a running or detached media call. Every
 * other call is a step of the turn's work, which WorkParts draws without coming here.
 */
export const ToolFallback: ToolCallMessagePartComponent = ({
  toolCallId,
  toolName,
  argsText,
  result,
  isError,
  status,
}) => {
  const part = useAuiState((s) => s.part) as { display?: unknown };
  const content = useAuiState((s) => s.message.content) as readonly unknown[];
  const messageId = useAuiState((s) => s.message.id);
  const display: DisplayPayload | undefined = isDisplayPayload(part.display)
    ? part.display
    : undefined;
  const resultText = typeof result === 'string' ? result : undefined;

  if (display?.type === 'local_artifact') {
    const imageDisplays = trustedImageDisplays(content);
    if (
      imageDisplays.length >= 2 &&
      imageDisplays.some((item) => item.tool_call_id === toolCallId)
    ) {
      if (imageDisplays[0]?.tool_call_id !== toolCallId) return null;
      return (
        <TrustedImageGallery
          turnId={messageId}
          artifacts={imageDisplays.flatMap((item) =>
            item.artifact === undefined ? [] : [item.artifact],
          )}
        />
      );
    }
  }

  if (display !== undefined && INLINE_DISPLAY_TYPES.has(display.type)) {
    return (
      <DisplayRouter
        payload={display}
        toolName={toolName}
        argsText={argsText}
        {...(resultText !== undefined ? { result: resultText } : {})}
        {...(isError !== undefined ? { isError } : {})}
      />
    );
  }

  return (
    <GenerationToolDisplay
      toolName={toolName}
      argsText={argsText}
      statusType={status.type}
      result={resultText}
    />
  );
};

// Assistant prose → sanitized markdown, its [n] linked to the turn's sources.
const ANSWER_PARTS = { Text: AnswerText, tools: { Fallback: ToolFallback } };
