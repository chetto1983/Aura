import { useState } from 'react';
import { Info, X } from 'lucide-react';
import { useTranslation } from 'react-i18next';
import type { CRMSchemaField } from './crmApi';
import { Button } from '@/components/ui/button';
import { Popover, PopoverContent, PopoverTrigger } from '@/components/ui/popover';

/** What a choice field's options mean, beside its select (#356): an ⓘ that opens, on a click, a tap
 * or the keyboard, every option with its description, the chosen one marked. It reads only, so
 * opening and closing it leaves the form as it was. A field none of whose options is described
 * shows nothing. */
export function CRMOptionHelp({
  code,
  field,
  chosen,
}: {
  readonly code: string;
  readonly field: CRMSchemaField;
  readonly chosen: string;
}) {
  const { t } = useTranslation();
  const [open, setOpen] = useState(false);
  const options = field.options ?? [];
  if (!options.some((option) => (option.description ?? '') !== '')) return null;
  const label =
    code === 'stage' ? t('crm.optionHelp.stage') : t('crm.optionHelp.open', { field: field.name });
  return (
    <Popover open={open} onOpenChange={setOpen}>
      <PopoverTrigger asChild>
        <Button type="button" variant="ghost" size="icon" aria-label={label}>
          <Info aria-hidden="true" />
        </Button>
      </PopoverTrigger>
      <PopoverContent
        align="end"
        aria-label={label}
        // Radix shifts a popover only along its side and flips it, so a cap taller than the room
        // left on a phone would run off the screen; the available height bounds it too. Only the
        // list scrolls, so the field's name and Chiudi stay in view.
        className="flex max-h-[min(60dvh,var(--radix-popover-content-available-height))] w-[min(22rem,calc(100vw-2rem))] flex-col p-3"
        onOpenAutoFocus={(event) => {
          // The list can be longer than the popover: bring the chosen option into view.
          const current = (event.currentTarget as HTMLElement).querySelector(
            '[aria-current="true"]',
          );
          current?.scrollIntoView({ block: 'nearest' });
        }}
      >
        <div className="mb-2 flex shrink-0 items-center justify-between gap-2">
          <p className="text-sm font-medium">{field.name}</p>
          <Button
            type="button"
            variant="ghost"
            size="icon"
            aria-label={t('crm.optionHelp.close')}
            onClick={() => {
              setOpen(false);
            }}
          >
            <X aria-hidden="true" />
          </Button>
        </div>
        <dl className="grid min-h-0 gap-1 overflow-y-auto">
          {options.map((option) => (
            <div
              key={option.id}
              aria-current={option.id === chosen ? 'true' : undefined}
              className="rounded-md px-2 py-1.5 aria-[current=true]:bg-accent aria-[current=true]:text-accent-foreground"
            >
              <dt className="text-sm font-medium">
                {option.label}
                {option.id === chosen && (
                  <span className="sr-only"> {t('crm.optionHelp.current')}</span>
                )}
              </dt>
              <dd className="text-xs text-text-muted">
                {(option.description ?? '') === '' ? t('crm.optionHelp.none') : option.description}
              </dd>
            </div>
          ))}
        </dl>
      </PopoverContent>
    </Popover>
  );
}
