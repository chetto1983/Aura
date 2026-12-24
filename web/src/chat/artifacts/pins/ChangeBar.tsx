import { X } from 'lucide-react';
import { useTranslation } from 'react-i18next';
import { ChangeCard, PinNumber } from './ChangeCard';
import { ChangeField, type ChangeSend } from './ChangeField';
import { PIN_CAPS, type Pin } from './pinProtocol';
import { targetName } from './targetName';
import { Button } from '@/components/ui/button';

/** Under the page: the changes written at its parts, one line each, and the box for the page as a
 *  whole. On a phone the open pin's box takes that box's place. */
export function ChangeBar({
  pins,
  active,
  docked,
  page,
  onPage,
  onOpen,
  onNote,
  onRemove,
  onSend,
  refused,
}: {
  readonly pins: readonly Pin[];
  readonly active: Pin | undefined;
  /** The open pin's box is here and not over the frame. */
  readonly docked: boolean;
  readonly page: string;
  readonly onPage: (note: string) => void;
  readonly onOpen: (n: number) => void;
  readonly onNote: (n: number, note: string) => void;
  readonly onRemove: (n: number) => void;
  readonly onSend: ChangeSend | undefined;
  /** The chat could not take them. */
  readonly refused: boolean;
}) {
  const { t } = useTranslation();
  const closed = pins.filter((pin) => pin.n !== active?.n);
  return (
    <div className="flex max-h-[50%] shrink-0 flex-col gap-1 border-t border-border bg-surface p-2">
      {closed.length > 0 && (
        <ol aria-label={t('artifacts.pins.list')} className="min-h-0 overflow-y-auto">
          {closed.map((pin) => {
            const remove = t('artifacts.pins.remove', { n: pin.n });
            return (
              <li key={pin.n} className="flex items-center">
                <Button
                  variant="ghost"
                  size="sm"
                  className="min-w-0 flex-1 justify-start gap-2 font-normal"
                  onClick={() => {
                    onOpen(pin.n);
                  }}
                >
                  <PinNumber n={pin.n} />
                  <span className="max-w-[45%] shrink-0 truncate text-text-muted">
                    {targetName(pin, t)}
                  </span>
                  <span className="truncate">{pin.note}</span>
                </Button>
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
      )}
      {refused && (
        <p role="alert" className="px-1 text-xs text-text">
          {t('artifacts.pins.refused')}
        </p>
      )}
      {pins.length >= PIN_CAPS.pins && (
        <p role="status" className="px-1 text-xs text-text-muted">
          {t('artifacts.pins.full')}
        </p>
      )}
      {docked && active !== undefined ? (
        <ChangeCard pin={active} onNote={onNote} onRemove={onRemove} onSend={onSend} />
      ) : (
        <ChangeField
          label={t('artifacts.pins.pageNote')}
          placeholder={t('artifacts.pins.page')}
          value={page}
          onChange={onPage}
          onSend={onSend}
        />
      )}
    </div>
  );
}
