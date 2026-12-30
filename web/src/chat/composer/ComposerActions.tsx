import type { MouseEvent } from 'react';
import { ComposerPrimitive } from '@assistant-ui/react';
import { ArrowUp, Mic, Square } from 'lucide-react';
import { useTranslation } from 'react-i18next';
import { Button } from '@/components/ui/button';

// The composer's buttons after the text: dictation, the correction of a running turn, and Stop or
// Send. Accent is reserved for the primary Send CTA only (UI-SPEC §Color list item 1); Stop is a
// neutral danger-tinted control so the accent stays scarce.

interface DictationButtonProps {
  readonly busy: boolean;
  readonly disabled: boolean;
  readonly onStart: () => void;
  readonly onStop: () => void;
}

// Dictation is ComposerPrimitive.Dictate / StopDictation — the same two buttons assistant-ui's
// own composer renders. They call the runtime's dictation session directly, so the onClick here
// carries only what the primitives do NOT know about: the phase the aria-live region announces,
// and the text length that tells a transcript-inserted session from an empty one.
export function DictationButton({ busy, disabled, onStart, onStop }: DictationButtonProps) {
  const { t } = useTranslation();
  const label = t(busy ? 'chat.dictation.stop' : 'chat.dictation.start');
  return busy ? (
    <ComposerPrimitive.StopDictation
      render={
        <Button
          type="button"
          size="icon"
          variant="ghost"
          aria-label={label}
          aria-pressed
          disabled={disabled}
          onClick={onStop}
          className="rounded-full text-text-muted hover:text-text"
        >
          <Square data-icon aria-hidden="true" className="size-3.5 fill-current" />
        </Button>
      }
    />
  ) : (
    <ComposerPrimitive.Dictate
      render={
        <Button
          type="button"
          size="icon"
          variant="ghost"
          aria-label={label}
          aria-pressed={false}
          disabled={disabled}
          onClick={onStart}
          className="rounded-full text-text-muted hover:text-text"
        >
          <Mic data-icon aria-hidden="true" className="size-4" />
        </Button>
      }
    />
  );
}

interface SteerButtonProps {
  readonly disabled: boolean;
  readonly className: string;
  readonly onClick: () => void;
}

export function SteerButton({ disabled, className, onClick }: SteerButtonProps) {
  const { t } = useTranslation();
  return (
    <Button
      type="button"
      size="icon"
      variant="ghost"
      aria-label={t('chat.steer.sendAria')}
      disabled={disabled}
      onClick={onClick}
      className={className}
    >
      <ArrowUp data-icon aria-hidden="true" className="size-4" />
    </Button>
  );
}

/** Stop for what no run of the thread shows yet: an answer on its way, a call that is approved. */
export interface ComposerStop {
  readonly busy: boolean;
  readonly onPress: () => void;
}

interface RunButtonProps {
  readonly stop: ComposerStop | undefined;
  readonly running: boolean;
  readonly stopDisabled: boolean;
  readonly sendDisabled: boolean;
  /** Runs before the send, which its preventDefault stops. */
  readonly onSend: (event: MouseEvent) => void;
  readonly className: string;
}

export function RunButton({
  stop,
  running,
  stopDisabled,
  sendDisabled,
  onSend,
  className,
}: RunButtonProps) {
  const { t } = useTranslation();
  if (stop !== undefined) {
    return (
      <Button
        type="button"
        size="icon"
        aria-label={t('chat.composer.stopAria')}
        aria-busy={stop.busy}
        disabled={stop.busy}
        onClick={stop.onPress}
        className={className}
      >
        <Square data-icon aria-hidden="true" className="size-3.5 fill-current" />
      </Button>
    );
  }
  return running ? (
    <Button asChild size="icon" className={className}>
      <ComposerPrimitive.Cancel aria-label={t('chat.composer.stopAria')} disabled={stopDisabled}>
        <Square data-icon aria-hidden="true" className="size-3.5 fill-current" />
      </ComposerPrimitive.Cancel>
    </Button>
  ) : (
    <Button asChild size="icon" className={className}>
      <ComposerPrimitive.Send
        aria-label={t('chat.composer.sendAria')}
        disabled={sendDisabled}
        onClick={onSend}
      >
        <ArrowUp data-icon aria-hidden="true" className="size-4" />
      </ComposerPrimitive.Send>
    </Button>
  );
}
