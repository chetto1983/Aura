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
  readonly className: string;
  readonly onClick: () => void;
}

export function SteerButton({ className, onClick }: SteerButtonProps) {
  const { t } = useTranslation();
  return (
    <Button
      type="button"
      size="icon"
      variant="ghost"
      aria-label={t('chat.steer.sendAria')}
      onClick={onClick}
      className={className}
    >
      <ArrowUp data-icon aria-hidden="true" className="size-4" />
    </Button>
  );
}

interface RunButtonProps {
  readonly running: boolean;
  readonly stopDisabled: boolean;
  readonly sendDisabled: boolean;
  readonly className: string;
}

export function RunButton({ running, stopDisabled, sendDisabled, className }: RunButtonProps) {
  const { t } = useTranslation();
  return running ? (
    <Button asChild size="icon" className={className}>
      <ComposerPrimitive.Cancel aria-label={t('chat.composer.stopAria')} disabled={stopDisabled}>
        <Square data-icon aria-hidden="true" className="size-3.5 fill-current" />
      </ComposerPrimitive.Cancel>
    </Button>
  ) : (
    <Button asChild size="icon" className={className}>
      <ComposerPrimitive.Send aria-label={t('chat.composer.sendAria')} disabled={sendDisabled}>
        <ArrowUp data-icon aria-hidden="true" className="size-4" />
      </ComposerPrimitive.Send>
    </Button>
  );
}
