import { useTranslation } from 'react-i18next';
import type { TFunction } from 'i18next';
import { X } from 'lucide-react';
import { PIN_CAPS, type Pin } from './pinProtocol';
import { Button } from '@/components/ui/button';
import { Textarea } from '@/components/ui/textarea';

function targetLine(pin: Pin, t: TFunction): string {
  if (pin.kind === 'area') {
    return t('artifacts.pins.area', {
      w: Math.round(pin.rect.width),
      h: Math.round(pin.rect.height),
    });
  }
  if (pin.text === undefined) return pin.selector ?? pin.tag ?? '';
  return pin.tag === undefined ? `"${pin.text}"` : `${pin.tag} "${pin.text}"`;
}

/** The numbered pins under the artifact, each with its target and the operator's note. */
export function PinList({
  pins,
  onNote,
  onRemove,
  onSend,
}: {
  readonly pins: readonly Pin[];
  readonly onNote: (n: number, note: string) => void;
  readonly onRemove: (n: number) => void;
  readonly onSend: () => void;
}) {
  const { t } = useTranslation();
  return (
    <div className="flex max-h-[40%] shrink-0 flex-col gap-2 overflow-y-auto border-t border-border px-3 pt-2">
      <ol className="flex flex-col gap-2">
        {pins.map((pin) => {
          const target = targetLine(pin, t);
          const remove = t('artifacts.pins.remove', { n: pin.n });
          return (
            <li key={pin.n} className="flex items-start gap-2">
              <span
                aria-hidden="true"
                className="mt-2.5 grid size-[22px] shrink-0 place-items-center rounded-full bg-primary text-xs font-bold tabular-nums text-primary-foreground"
              >
                {pin.n}
              </span>
              <div className="flex min-w-0 flex-1 flex-col gap-1">
                <span className="truncate pt-1 text-xs text-text-muted" title={target}>
                  {target}
                </span>
                <Textarea
                  aria-label={t('artifacts.pins.note', { n: pin.n })}
                  value={pin.note}
                  maxLength={PIN_CAPS.note}
                  rows={2}
                  className="min-h-12 text-sm"
                  onChange={(event) => {
                    onNote(pin.n, event.target.value);
                  }}
                />
              </div>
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
            </li>
          );
        })}
      </ol>
      {pins.length >= PIN_CAPS.pins && (
        <p role="status" className="text-xs text-text-muted">
          {t('artifacts.pins.full')}
        </p>
      )}
      <div className="sticky bottom-0 flex justify-end bg-surface py-2">
        <Button disabled={pins.length === 0} onClick={onSend}>
          {t('artifacts.pins.send', { count: pins.length })}
        </Button>
      </div>
    </div>
  );
}
