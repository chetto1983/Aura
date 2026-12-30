import { lazy, Suspense, useRef, useState } from 'react';
import { Check, ChevronDown, Globe } from 'lucide-react';
import { useTranslation } from 'react-i18next';
import type { CountryCode } from 'libphonenumber-js/max';
import { countryList, rememberCountry, searchCountries } from './phoneEntry';
import { Button } from '@/components/ui/button';
import {
  Command,
  CommandEmpty,
  CommandInput,
  CommandItem,
  CommandList,
} from '@/components/ui/command';
import { Popover, PopoverContent, PopoverTrigger } from '@/components/ui/popover';

// A chunk that does not arrive leaves the flag's frame empty rather than losing the form.
const Flags = lazy(() => import('./phoneFlags').catch(() => ({ default: () => null })));

function Flag({ code }: { readonly code: CountryCode }) {
  return (
    <span
      data-flag={code}
      aria-hidden="true"
      className="inline-flex h-4 w-[23px] shrink-0 overflow-hidden rounded-[3px] border border-border-strong bg-surface-2"
    >
      <Suspense fallback={null}>
        <Flags code={code} />
      </Suspense>
    </span>
  );
}

interface Props {
  readonly country: CountryCode | undefined;
  /** Marks the list, which is portalled, as part of its phone box. */
  readonly box: string;
  readonly onChoose: (country: CountryCode) => void;
  /** Takes the focus once the list has closed on a choice: the number is what is typed next. */
  readonly focusNumber: () => void;
}

/** The country of a phone box: its flag, and the list of all of them with their codes. */
export function CRMPhoneCountry({ country, box, onChoose, focusNumber }: Props) {
  const { t, i18n } = useTranslation();
  const [open, setOpen] = useState(false);
  const [query, setQuery] = useState('');
  const picked = useRef(false);
  const button = useRef<HTMLButtonElement>(null);
  const all = countryList(i18n.language);
  const chosen = all.find((item) => item.code === country);
  const ordered =
    chosen === undefined ? all : [chosen, ...all.filter((item) => item.code !== chosen.code)];
  const name = chosen === undefined ? t('crm.phone.none') : `${chosen.name}, +${chosen.dial}`;
  return (
    <Popover
      open={open}
      onOpenChange={(next) => {
        setOpen(next);
        setQuery('');
        if (next) picked.current = false;
      }}
    >
      <PopoverTrigger asChild>
        <Button
          ref={button}
          type="button"
          variant="ghost"
          aria-label={t('crm.phone.country', { country: name })}
          className="h-auto min-h-[42px] gap-1 rounded-r-none px-2.5 focus-visible:bg-surface-2 focus-visible:ring-0"
        >
          {country === undefined ? (
            <Globe aria-hidden="true" className="text-text-muted" />
          ) : (
            <Flag code={country} />
          )}
          <ChevronDown aria-hidden="true" className="size-3 text-text-muted" />
        </Button>
      </PopoverTrigger>
      <PopoverContent
        align="start"
        collisionPadding={8}
        aria-label={t('crm.phone.list')}
        data-phone-countries={box}
        onCloseAutoFocus={(event) => {
          if (picked.current) {
            event.preventDefault();
            focusNumber();
          } else if (document.activeElement === document.body) {
            // Radix gives the button the focus back after Escape, not after a click outside.
            button.current?.focus();
          }
        }}
        className="w-72 max-w-[calc(100vw-1rem)] p-0"
      >
        <Command shouldFilter={false} label={t('crm.phone.list')}>
          <CommandInput
            value={query}
            onValueChange={setQuery}
            placeholder={t('crm.phone.search')}
          />
          <CommandList className="max-h-[min(300px,calc(var(--radix-popover-content-available-height)-3rem))]">
            <CommandEmpty>{t('crm.phone.noMatch')}</CommandEmpty>
            {searchCountries(ordered, query).map((item) => (
              <CommandItem
                key={item.code}
                value={item.code}
                aria-current={item.code === country}
                // Off-screen rows skip layout: without it 245 of them open slowly on a phone.
                className="min-h-[44px] [contain-intrinsic-size:auto_44px] [content-visibility:auto]"
                onSelect={() => {
                  rememberCountry(item.code);
                  onChoose(item.code);
                  picked.current = true;
                  setOpen(false);
                }}
              >
                <Flag code={item.code} />
                <span className="min-w-0 flex-1 truncate">{item.name}</span>{' '}
                <span className="text-text-muted tabular-nums">+{item.dial}</span>
                <Check aria-hidden="true" className={item.code === country ? '' : 'invisible'} />
              </CommandItem>
            ))}
          </CommandList>
        </Command>
      </PopoverContent>
    </Popover>
  );
}
