import { useAui, useAuiState, ComposerPrimitive } from '@assistant-ui/react';
import { Paperclip } from 'lucide-react';
import {
  useCallback,
  useContext,
  useEffect,
  useId,
  useLayoutEffect,
  useRef,
  useState,
  type MouseEvent,
  type RefObject,
  type SyntheticEvent,
} from 'react';
import { flushSync } from 'react-dom';
import { useTranslation } from 'react-i18next';
import { usePhoneShell } from '../shell/breakpoints';
import { DraftKeeper } from './DraftKeeper';
import { AttachmentChip } from './attachments/AttachmentChip';
import {
  DictationButton,
  RunButton,
  SteerButton,
  type ComposerStop,
} from './composer/ComposerActions';
import { GarageMentionPicker } from './composer/GarageMentionPicker';
import { PhoneToolbarEnd, PhoneToolbarStart } from './composer/PhoneToolbar';
import { SkillPicker } from './composer/SkillPicker';
import type { ComposerSkillRow } from './composer/api';
import { registerChatSender, returnToSender } from './composer/chatSender';
import { registerComposerAttach } from './composer/composerAttach';
import { isInSlashWord, resolveSlashSubmission } from './composer/skillTrigger';
import { ComposerDraftKeyContext, readUnsent } from './unsentText';
import { useVoiceMode } from './voice/voiceModeContext';
import { Button } from '@/components/ui/button';
import { Select } from '@/components/ui/select';
import { cn } from '@/lib/utils';

// Composer: the query input + the Send↔Stop swap. Enter sends / Shift+Enter
// newlines / Esc cancels are handled by ComposerPrimitive.Input. Stop is
// ComposerPrimitive.Cancel → api.thread().cancelRun() → the external-store
// onCancel aborts the in-flight fetch (the server streamSSE unwinds on ctx.Done).
//
// The Mic is DICTATION, and only dictation: it toggles the runtime dictation session
// (the dictationAdapter's onSpeech inserts an editable transcript natively) and
// announces listening/transcribing/error via an aria-live region. Where STT is not
// configured, or dictation is otherwise unavailable, the mic is NOT rendered at all.
//
// It used to fall back to recording an audio ATTACHMENT (MediaRecorder →
// composer.addAttachment) so the control was never a dead end. That fallback is gone:
// the attachment reached the model as audio bytes, not as words, which is precisely
// the thing speech in this product must never be. A mic that is absent says "not here";
// a mic that quietly sends something else says nothing and is believed.
//
// On a phone the controls share one row with the text (PhoneToolbar); from 48rem up they sit in a
// toolbar under it.

const EMPTY_SKILLS: readonly ComposerSkillRow[] = [];

interface ComposerProps {
  readonly inputRef?: RefObject<HTMLTextAreaElement | null>;
  readonly onInputAvailable?: (input: HTMLTextAreaElement | null) => void;
  readonly approvalLocked?: boolean;
  /** RS-07 §4.2: blocks ONLY Send (typing stays free) while the thread's detached run is live. */
  readonly sendBlocked?: boolean;
  readonly steerAvailable?: boolean; // D-10: true while the live run for this thread is steerable.
  /** Offered in place of Send, and under the approval lock too. */
  readonly stop?: ComposerStop | undefined;
  readonly onSteerSubmit?: (text: string) => void; // D-10: routes composer text as a steer.
  /** Text a submit took from the composer and a refusal gave back, once per id. */
  readonly returnedDraft?: ComposerReturnedDraft | undefined;
  readonly draftPrompt?: ComposerDraftPrompt | undefined;
  readonly onDraftPromptConsumed?: ((nonce: number) => void) | undefined;
  readonly skills?: readonly ComposerSkillRow[];
  /** Runs a '/' COMMAND (a verb the composer performs) by name. Absent ⇒ the menu lists
   * skills only — a command row that cannot act is worse than no row. */
  readonly onCommand?: ((name: string) => void) | undefined;
  /** 37E reasoning-effort selector: the currently selected symbol (default 'auto'). */
  readonly effort?: string;
  /** The advertised effort levels to render — auto-first, dynamic (D-13). Absent/empty ⇒ the
   * selector is not rendered at all (e.g. the Composer mounted without the effort wiring). */
  readonly effortLevels?: readonly string[];
  readonly onEffortChange?: (effort: string) => void;
}

export interface ComposerDraftPrompt {
  readonly text: string;
  readonly nonce: number;
  /** What the operator already typed stays, after this text. */
  readonly keepTyped?: boolean;
}

export interface ComposerReturnedDraft {
  readonly id: string;
  readonly draft: string;
}

type DictationPhase = 'idle' | 'listening' | 'transcribing' | 'error';

export function Composer({
  inputRef,
  onInputAvailable,
  approvalLocked = false,
  sendBlocked = false,
  steerAvailable = false,
  stop,
  onSteerSubmit,
  returnedDraft,
  draftPrompt,
  onDraftPromptConsumed,
  skills,
  onCommand,
  effort,
  effortLevels,
  onEffortChange,
}: ComposerProps) {
  const { t } = useTranslation();
  const aui = useAui();
  const phone = usePhoneShell();
  const draftKey = useContext(ComposerDraftKeyContext);
  const isRunning = useAuiState((s) => s.thread.isRunning);
  const dictation = useAuiState((s) => s.composer.dictation);
  const { caps, markTurnDictated } = useVoiceMode();
  const fallbackComposerInputRef = useRef<HTMLTextAreaElement | null>(null);
  const composerInputRef = inputRef ?? fallbackComposerInputRef;
  // The library drops the files of a picker whose button has unmounted, and a phone turned inside
  // the camera can cross 48rem either way. So one button, which stays, opens every picker: drawn by
  // the phone's row, or at the wide layout's first use of its paperclip.
  const pickerRef = useRef<HTMLButtonElement>(null);
  const [pickerHeld, setPickerHeld] = useState(phone);
  if (phone && !pickerHeld) setPickerHeld(true);
  const openHeldPicker = (event: MouseEvent) => {
    event.preventDefault();
    flushSync(() => {
      setPickerHeld(true);
    });
    pickerRef.current?.click();
  };

  // An artifact edited in the preview goes into this composer's next message (composerAttach.ts).
  useEffect(() => registerComposerAttach((file) => aui.composer.addAttachment(file)), [aui]);
  const previousApprovalLockedRef = useRef(approvalLocked);
  const appliedDraftNonce = useRef<number | undefined>(undefined);
  const returnedDraftId = useRef<string | undefined>(undefined);
  const [captureGeneration, setCaptureGeneration] = useState({
    approvalLocked,
    epoch: 0,
  });
  if (captureGeneration.approvalLocked !== approvalLocked) {
    setCaptureGeneration({
      approvalLocked,
      epoch: captureGeneration.epoch + (approvalLocked ? 1 : 0),
    });
  }
  const captureEpoch = captureGeneration.epoch;
  const [dictationCaptureEpoch, setDictationCaptureEpoch] = useState(0);
  const [dictationPhase, setDictationPhase] = useState<DictationPhase>('idle');
  const dictationStartLen = useRef(0);
  const wasDictating = useRef(false);
  const suppressedDictationRef = useRef<
    { readonly draft: string; readonly draftKey: string | null; sawActive: boolean } | undefined
  >(undefined);
  // Whether the mic can be a DICTATION button at all — if it cannot, there is no mic,
  // because ComposerPrimitive.Dictate renders itself DISABLED rather than absent, and a
  // disabled control that never becomes enabled is a dead end.
  //
  // Read from the runtime state directly rather than through useComposerDictate's `disabled`,
  // which answers a different question: it is `dictation != null || !capabilities.dictation ||
  // !isEditing`, so it is ALSO true while a session is running. Gating availability on it
  // swapped the mic back to the recorder the instant dictation started — the operator could
  // not stop what they had just begun. Measured 2026-08-22 in Linux Chrome, where the fake
  // media device starts the session immediately; on a host whose real device is slower the
  // session never opened and the bug stayed invisible.
  const dictationUnavailable = useAuiState(
    (s) => !s.thread.capabilities.dictation || !s.composer.isEditing,
  );
  const canDictate = caps.stt && !dictationUnavailable;
  const isDictating = dictation != null;
  const activeDictationPhase = dictationCaptureEpoch === captureEpoch ? dictationPhase : 'idle';
  // An attachment still being uploaded blocks the send, exactly as hasBlockingUploads did —
  // but the state is the runtime's, published by the adapter's generator.
  const uploading = useAuiState((s) =>
    s.composer.attachments.some((a) => a.status.type === 'running'),
  );
  const sendDisabled = approvalLocked || sendBlocked || uploading;
  // D-10: assistant-ui disables Send while running (no thread.capabilities.queue) — steer needs its own control.
  const steering = isRunning && steerAvailable;
  const submitSteer = () => {
    const text = aui.composer.getState().text;
    if (text.trim().length === 0) return;
    aui.composer.setText('');
    onSteerSubmit?.(text);
  };

  // The changes asked in the side panel go as a message of their own (chatSender.ts), under the
  // rules of the buttons here: none while an answer is awaited or Stop has Send's place, a steer
  // while a run is live.
  useEffect(
    () =>
      registerChatSender((text) => {
        if (approvalLocked || sendBlocked || stop !== undefined) return false;
        if (isRunning && !steering) return false;
        if (steering) onSteerSubmit?.(text);
        else aui.thread.append(text);
        return true;
      }),
    [approvalLocked, aui, isRunning, onSteerSubmit, sendBlocked, steering, stop],
  );

  useLayoutEffect(() => {
    onInputAvailable?.(composerInputRef.current);
    return () => {
      onInputAvailable?.(null);
    };
  }, [composerInputRef, onInputAvailable]);

  useLayoutEffect(() => {
    const becameLocked = approvalLocked && !previousApprovalLockedRef.current;
    previousApprovalLockedRef.current = approvalLocked;
    if (!becameLocked) return;

    const dictationBusy =
      dictationPhase === 'listening' || dictationPhase === 'transcribing' || isDictating;
    if (dictationBusy) {
      suppressedDictationRef.current = {
        draft: aui.composer.getState().text,
        draftKey,
        sawActive: isDictating || wasDictating.current,
      };
      aui.composer.stopDictation();
    }
  }, [approvalLocked, aui, captureEpoch, dictationPhase, draftKey, isDictating]);

  // Skill / command picker (WEBSKILL-01/03): the '/'-triggered ARIA combobox. The composer
  // text is read reactively and every decision (trigger, filter, wrap-around active index,
  // key→action) lives in the pure skillPickerModel, so this component only maps state → ARIA.
  const skillList = skills ?? EMPTY_SKILLS;
  const approvalHintId = useId();

  // Focus + caret at `at`, or at the end of whatever the composer now holds. The '/' picker needs it
  // after a mouse pick (see SkillPicker.execute); it is also simply where the caret belongs
  // once text has been written into the composer on the operator's behalf.
  const focusComposer = useCallback(
    (at?: number) => {
      const input = composerInputRef.current;
      if (!input) return;
      input.focus();
      const caret = at ?? input.value.length;
      input.setSelectionRange(caret, caret);
    },
    [composerInputRef],
  );
  const focusComposerEnd = useCallback(() => {
    focusComposer();
  }, [focusComposer]);

  // A command sent as the whole message runs from here: once the runtime has taken the message, it
  // has taken the attached files with it.
  const sendCommand = (event: SyntheticEvent) => {
    const { command } = resolveSlashSubmission(aui.composer.getState().text, skillList);
    if (command === null || onCommand === undefined) return;
    event.preventDefault();
    aui.composer.setText('');
    onCommand(command);
  };

  useEffect(() => {
    if (
      approvalLocked ||
      draftPrompt === undefined ||
      draftPrompt.nonce === appliedDraftNonce.current
    )
      return;
    appliedDraftNonce.current = draftPrompt.nonce;
    const typed = draftPrompt.keepTyped === true ? aui.composer.getState().text : '';
    aui.composer.setText(typed === '' ? draftPrompt.text : `${draftPrompt.text}\n\n${typed}`);
    composerInputRef.current?.focus();
    onDraftPromptConsumed?.(draftPrompt.nonce);
  }, [approvalLocked, aui, composerInputRef, draftPrompt, onDraftPromptConsumed]);

  // Unlike a draft prompt, returned text was the operator's own: whatever they typed since stays,
  // after it.
  useEffect(() => {
    if (returnedDraft === undefined || returnedDraft.id === returnedDraftId.current) return;
    returnedDraftId.current = returnedDraft.id;
    if (returnToSender(returnedDraft.draft)) return;
    const typed = aui.composer.getState().text;
    aui.composer.setText(
      typed.trim().length === 0 ? returnedDraft.draft : `${returnedDraft.draft}\n${typed}`,
    );
  }, [aui, returnedDraft]);

  // Detect a dictation session ending. If the transcript was inserted (the composer text
  // grew via onSpeech), mark the turn dictated for auto-speak parity (D-07). If nothing was
  // inserted (an empty transcript or an /api/stt error), surface chat.dictation.error and
  // leave the mic usable (D-10). The insert lands before the session tears down (Landmine #1).
  useEffect(() => {
    const suppressed = suppressedDictationRef.current;
    if (suppressed !== undefined) {
      if (isDictating) {
        suppressed.sawActive = true;
        return;
      }
      const composer = aui.composer;
      // Another conversation may be open by now, with a text of its own.
      const draft =
        suppressed.draftKey === draftKey ? suppressed.draft : readUnsent(draftKey ?? '');
      if (composer.getState().text !== draft) composer.setText(draft);
      if (suppressed.sawActive || !approvalLocked) {
        suppressedDictationRef.current = undefined;
        wasDictating.current = false;
      }
      return;
    }
    if (isDictating) {
      wasDictating.current = true;
      return;
    }
    if (!wasDictating.current) return;
    wasDictating.current = false;
    const inserted = aui.composer.getState().text.length > dictationStartLen.current;
    if (inserted) {
      markTurnDictated();
      setDictationPhase('idle');
    } else {
      setDictationPhase((phase) => (phase === 'idle' ? 'idle' : 'error'));
    }
  }, [approvalLocked, draftKey, isDictating, aui, markTurnDictated]);

  // Paste and drop are the primitives': ComposerPrimitive.Input pastes files itself
  // (addAttachmentOnPaste, default true) and ComposerPrimitive.AttachmentDropzone owns the
  // whole drag sequence. Both used to be re-implemented here on top of them — which for paste
  // was not merely redundant: the primitive added the pasted file and the handler beside it
  // added the same file again, so one paste produced two attachments.

  // armDictation records what the session is about to be measured against. ComposerPrimitive
  // .Dictate opens the session itself; this only notes the epoch the phase belongs to and the
  // text length, because "did a transcript arrive" is length-after > length-before and there
  // is no other signal for an empty transcript or a failed /api/stt.
  const armDictation = () => {
    if (approvalLocked) return;
    suppressedDictationRef.current = undefined;
    setDictationCaptureEpoch(captureEpoch);
    dictationStartLen.current = aui.composer.getState().text.length;
    setDictationPhase('listening');
  };

  const visibleDictationPhase = approvalLocked ? 'idle' : activeDictationPhase;
  const dictationBusy =
    visibleDictationPhase === 'listening' || visibleDictationPhase === 'transcribing';
  const dictationAnnouncement =
    visibleDictationPhase === 'listening'
      ? t('chat.dictation.listening')
      : visibleDictationPhase === 'transcribing'
        ? t('chat.dictation.transcribing')
        : visibleDictationPhase === 'error'
          ? t('chat.dictation.error')
          : '';

  // No mic at all where dictation is unavailable: the primitives render themselves DISABLED
  // rather than absent, and the audio-attachment fallback that used to stand in its place sent
  // the model bytes instead of words.
  const dictationButton = canDictate ? (
    <DictationButton
      busy={dictationBusy}
      disabled={approvalLocked}
      onStart={armDictation}
      onStop={() => {
        setDictationPhase('transcribing');
      }}
    />
  ) : null;
  // ml-auto, not a spacer: in the toolbar the send is the only control anchored to the far end, so
  // the gap before it is its own margin rather than an empty element a screen reader would have
  // to skip.
  const anchor = phone ? '' : 'ml-auto ';
  const steerButton = steering ? (
    <SteerButton
      disabled={approvalLocked}
      className={`${anchor}rounded-full text-accent-text hover:text-accent-text`}
      onClick={submitSteer}
    />
  ) : null;
  const runButton = (
    <RunButton
      stop={stop}
      running={isRunning}
      stopDisabled={approvalLocked}
      sendDisabled={sendDisabled}
      onSend={sendCommand}
      className={`${anchor}rounded-full`}
    />
  );
  // What sits above the row takes the card's whole width, clear of its round corners.
  const aboveRow = phone && 'col-span-full px-3 pt-2';

  return (
    // The trigger root groups the '/' and '@' popovers with the input they read from. Each
    // registers by character, so both share assistant-ui's trigger state machine.
    <ComposerPrimitive.TriggerPopoverRoot>
      <DraftKeeper />
      {/* Root is the FORM — it is what turns Enter and the Send button into a submit — so the
          dropzone is NESTED inside it, exactly as assistant-ui's own composer nests it. Merging
          the two by handing Root a `render` of the dropzone replaces the form element with a
          div, and the composer then looks perfect and sends nothing. */}
      <ComposerPrimitive.Root
        onSubmit={sendCommand}
        className={
          phone
            ? 'chat-composer relative mx-2 flex shrink-0 flex-col'
            : 'chat-composer relative mx-3 mb-3 flex shrink-0 flex-col sm:mx-4'
        }
      >
        <ComposerPrimitive.AttachmentDropzone
          data-testid="chat-composer"
          aria-disabled={approvalLocked}
          aria-describedby={approvalLocked ? approvalHintId : undefined}
          // The dropzone owns dragenter/over/leave/drop: it refuses a drop the thread has no
          // attachment capability for, tracks leaving through a child correctly, and publishes
          // data-dragging while a file is over the composer — which is what the dashed border
          // reads. The two handlers it replaced called preventDefault and nothing else, so a
          // drag gave the operator no feedback at all.
          disabled={approvalLocked}
          className={cn(
            'flex flex-col gap-2 rounded-[var(--radius-xl)] border border-border bg-surface p-2 shadow-[var(--shadow-popover)] transition-colors data-[dragging=true]:border-dashed data-[dragging=true]:border-accent',
            // 48px with the border: a 44px row and a pixel around it.
            phone && 'grid grid-cols-[auto_minmax(0,1fr)_auto] items-end gap-1 p-px',
          )}
        >
          {approvalLocked ? (
            <p id={approvalHintId} className={cn('px-1 text-xs text-warning', aboveRow)}>
              {t('approval.lock')}
            </p>
          ) : null}
          {/* A disabled fieldset would take Stop with it. Every other control has the lock itself. */}
          <fieldset disabled={approvalLocked && stop === undefined} className="contents">
            <SkillPicker
              skills={skillList}
              disabled={approvalLocked}
              onCommand={onCommand}
              onSelect={focusComposer}
            />
            <GarageMentionPicker
              disabled={approvalLocked || isRunning}
              onSelect={focusComposerEnd}
            />
            <div className={cn('flex flex-wrap gap-2 empty:hidden', aboveRow)}>
              <ComposerPrimitive.Attachments>
                {({ attachment }) => (
                  <AttachmentChip attachment={attachment} disabled={approvalLocked} />
                )}
              </ComposerPrimitive.Attachments>
            </div>
            {/* Live region: announces the dictation state to screen readers; kept mounted so the
          transition is picked up (empty + sr-only while idle). */}
            <p
              role="status"
              aria-live="polite"
              className={
                dictationAnnouncement === ''
                  ? 'sr-only'
                  : cn(
                      'px-1 text-[0.75rem] text-text-muted [font-variant-numeric:tabular-nums]',
                      aboveRow,
                    )
              }
            >
              {dictationAnnouncement}
            </p>
            {/* DOM order is reading order at every width, and the input is the same element on both
              sides of 48rem, so a window that crosses it keeps the draft, the caret and the focus.
              From 48rem the text has a line of its own: sharing one with the desktop's controls left
              it too narrow to read. */}
            {pickerHeld ? (
              <ComposerPrimitive.AddAttachment
                multiple
                render={<button ref={pickerRef} type="button" hidden />}
              />
            ) : null}
            {phone ? (
              <fieldset disabled={approvalLocked} className="contents">
                <PhoneToolbarStart
                  pickerRef={pickerRef}
                  locked={approvalLocked}
                  skills={skillList}
                  effort={effort ?? 'auto'}
                  effortLevels={effortLevels ?? []}
                  onEffortChange={onEffortChange}
                  onSkillChosen={focusComposerEnd}
                />
              </fieldset>
            ) : null}
            <ComposerPrimitive.Input
              ref={composerInputRef}
              rows={1}
              placeholder={t('chat.composer.placeholder')}
              aria-label={t('chat.composer.placeholder')}
              // The combobox ARIA is published by the primitive while the '/'-menu is open and
              // withdrawn when it closes, so the input stays a plain role=textbox at rest —
              // the property shell.spec.ts asserts, and the reason screen readers no longer
              // announce a listbox popup on every ordinary message.
              disabled={approvalLocked}
              onKeyDown={(e) => {
                const box = e.currentTarget;
                if (e.key !== 'Enter' || e.shiftKey || e.nativeEvent.isComposing) return;
                // The highlighted row of an open menu takes it.
                if (box.hasAttribute('aria-activedescendant')) return;
                if (steering) {
                  e.preventDefault();
                  submitSteer();
                } else if (isInSlashWord(box.value, box.selectionStart)) {
                  // A menu open on a word that no row answers would swallow it.
                  e.preventDefault();
                  box.form?.requestSubmit();
                }
              }}
              className={cn(
                'max-h-40 min-h-[44px] w-full resize-none bg-transparent px-3 py-2 text-[1.0625rem] leading-relaxed text-text outline-none placeholder:text-text-faint focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-accent',
                // Two fifths of the page as it is now, keyboard included. One line stands in the
                // middle of its 44px, level with the buttons beside it.
                phone && 'max-h-[40dvh] min-w-0 px-2 py-[calc((44px-1lh)/2)]',
              )}
            />
            {phone ? (
              <PhoneToolbarEnd
                running={isRunning || stop !== undefined}
                dictation={dictationButton}
                steer={steerButton}
                run={runButton}
              />
            ) : (
              <div className="flex items-center gap-1">
                {/* The hidden input is the primitive's now: AddAttachment opens the dialog,
                    filters by the adapter's `accept`, and feeds add() directly. */}
                <ComposerPrimitive.AddAttachment
                  multiple
                  onClick={openHeldPicker}
                  render={
                    <Button
                      type="button"
                      size="icon"
                      variant="ghost"
                      aria-label={t('chat.attachments.add')}
                      disabled={approvalLocked}
                      className="rounded-full text-text-muted hover:text-text"
                    >
                      <Paperclip data-icon aria-hidden="true" className="size-4" />
                    </Button>
                  }
                />
                {dictationButton}
                {/* Reasoning-effort selector (WEBMODEL-01/03, D-13): the cockpit's compact select —
              keyboard- and screen-reader-correct, and separate from the textbox so it never
              reclassifies the input or intercepts Enter-send / paste / drop. It renders ONLY the
              model's advertised levels (effortLevels, auto-first); absent ⇒ not rendered. */}
                {effortLevels !== undefined && effortLevels.length > 0 ? (
                  <Select
                    aria-label={t('chat.composer.effort.ariaLabel')}
                    value={effort ?? 'auto'}
                    disabled={approvalLocked}
                    onValueChange={(next) => {
                      onEffortChange?.(next);
                    }}
                    options={effortLevels.map((level) => ({
                      value: level,
                      label: t(`chat.composer.effort.${level}`),
                    }))}
                    size="sm"
                    className="ml-1 h-8 w-auto rounded-full border-border bg-surface-2 pl-3 text-[0.75rem] font-medium tracking-tight text-text-muted hover:text-text [font-variant-caps:all-small-caps]"
                  />
                ) : null}
                {steerButton}
                {runButton}
              </div>
            )}
          </fieldset>
        </ComposerPrimitive.AttachmentDropzone>
      </ComposerPrimitive.Root>
    </ComposerPrimitive.TriggerPopoverRoot>
  );
}
