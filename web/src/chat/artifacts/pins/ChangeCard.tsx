import type { CSSProperties } from 'react';
import { X } from 'lucide-react';
import { useTranslation } from 'react-i18next';
import { ChangeField, type ChangeSend } from './ChangeField';
import type { Pin } from './pinProtocol';
import { targetName } from './targetName';
import { Button } from '@/components/ui/button';

export function PinNumber({ n }: { readonly n: number }) {
  return (
    <span
      aria-hidden="true"
      className="grid size-[22px] shrink-0 place-items-center rounded-full bg-primary text-xs font-bold tabular-nums text-primary-foreground"
    >
      {n}
    </span>
  );
}

/** What to change at one pin. `style` puts it over the frame; without it, it stays in the bar. */
export function ChangeCard({
  pin,
  onNote,
  onRemove,
  onSend,
  style,
}: {
  readonly pin: Pin;
  readonly onNote: (n: number, note: string) => void;
  readonly onRemove: (n: number) => void;
  readonly onSend: ChangeSend | undefined;
  readonly style?: CSSProperties | undefined;
}) {
  const { t } = useTranslation();
  const name = targetName(pin, t);
  const remove = t('artifacts.pins.remove', { n: pin.n });
  return (
    <div
      role="group"
      aria-label={name}
      style={style}
      className={style === undefined ? '' : 'absolute z-10 rounded-[var(--radius-md)] shadow-lg'}
    >
      <ChangeField
        key={pin.n}
        focused
        label={t('artifacts.pins.note', { name })}
        placeholder={t('artifacts.pins.here')}
        value={pin.note}
        onChange={(note) => {
          onNote(pin.n, note);
        }}
        onSend={onSend}
      >
        <div className="flex items-center gap-2 ps-3">
          <PinNumber n={pin.n} />
          <span className="min-w-0 flex-1 truncate text-xs text-text-muted" title={name}>
            {name}
          </span>
          <Button
            variant="ghost"
            size="icon"
            aria-label={remove}
            title={remove}
            onClick={() => {
              onRemove(pin.n);
            }}
          >
            <X />
          </Button>
        </div>
      </ChangeField>
    </div>
  );
}
