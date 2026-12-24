import { useEffect, useRef, type ReactNode } from 'react';
import { ArrowUp } from 'lucide-react';
import { useTranslation } from 'react-i18next';
import { PIN_CAPS } from './pinProtocol';
import { Button } from '@/components/ui/button';

/** Sends every change written so far, wherever the arrow is pressed. */
export interface ChangeSend {
  /** How many changes have words. */
  readonly count: number;
  readonly send: () => void;
}

/** A line to write a change in, and the arrow that sends. Without `onSend` there is no chat to
 *  send to. */
export function ChangeField({
  label,
  placeholder,
  value,
  onChange,
  onSend,
  focused = false,
  children,
}: {
  readonly label: string;
  readonly placeholder: string;
  readonly value: string;
  readonly onChange: (value: string) => void;
  readonly onSend: ChangeSend | undefined;
  /** Takes the focus as it opens. */
  readonly focused?: boolean;
  readonly children?: ReactNode;
}) {
  const { t } = useTranslation();
  const field = useRef<HTMLTextAreaElement>(null);
  useEffect(() => {
    if (focused) field.current?.focus({ preventScroll: true });
  }, [focused]);
  const send = onSend === undefined ? '' : t('artifacts.pins.send', { count: onSend.count });
  return (
    <div className="rounded-[var(--radius-md)] border border-border-strong bg-surface-2 focus-within:border-accent">
      {children}
      <div className="flex items-end gap-1 ps-3 pe-0.5">
        <textarea
          ref={field}
          aria-label={label}
          placeholder={placeholder}
          value={value}
          rows={1}
          maxLength={PIN_CAPS.note}
          onChange={(event) => {
            onChange(event.target.value);
          }}
          onKeyDown={(event) => {
            if (event.key !== 'Enter' || event.shiftKey || event.nativeEvent.isComposing) return;
            if (onSend === undefined) return;
            event.preventDefault();
            if (onSend.count > 0) onSend.send();
          }}
          className="field-sizing-content max-h-32 min-h-11 min-w-0 flex-1 resize-none bg-transparent py-2.5 text-base text-text outline-none placeholder:text-text-muted md:text-sm"
        />
        {onSend !== undefined && (
          <Button
            size="icon"
            aria-label={send}
            title={send}
            disabled={onSend.count === 0}
            onClick={onSend.send}
            className="my-px w-auto min-w-[44px] rounded-full px-3"
          >
            {onSend.count > 1 && <span aria-hidden="true">{onSend.count}</span>}
            <ArrowUp aria-hidden="true" />
          </Button>
        )}
      </div>
    </div>
  );
}
