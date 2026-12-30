import { useId, useRef, useState } from 'react';
import { Plus, X } from 'lucide-react';
import { useTranslation } from 'react-i18next';
import { getCountryCallingCode } from 'libphonenumber-js/max';
import { CRMPhoneCountry } from './CRMPhoneCountry';
import { e164Phone, isTwoPhones } from './phone';
import {
  chooseCountry,
  defaultCountry,
  draftOf,
  entryFor,
  isInternational,
  tidyDraft,
  typedDraft,
  type PhoneDraft,
} from './phoneEntry';
import { Button } from '@/components/ui/button';
import { Input } from '@/components/ui/input';
import { cn } from '@/lib/utils';

interface Row extends PhoneDraft {
  /** Stays with its box while others are added or removed around it. */
  readonly key: number;
  /** What the form holds for it: the stored value until the person changes the box. */
  readonly entry: string;
}

function rowOf(entry: string, key: number): Row {
  return { key, entry, ...draftOf(entry, defaultCountry()) };
}

interface Props {
  readonly id: string;
  readonly label: string;
  readonly values: readonly string[];
  readonly onChange: (values: readonly string[]) => void;
}

/** A record's phone numbers: one box each, and one more to add. The boxes hold their own country
 * and text, read off the values once: the form changes them only through here. */
export function CRMPhoneList({ id, label, values, onChange }: Props) {
  const { t } = useTranslation();
  const [rows, setRows] = useState<readonly Row[]>(() =>
    (values.length === 0 ? [''] : values).map(rowOf),
  );
  const commit = (next: readonly Row[]) => {
    setRows(next);
    onChange(next.map((row) => row.entry));
  };
  const last = rows.at(-1);
  return (
    <div className="flex flex-col gap-1.5">
      {rows.map((row, index) => (
        <PhoneBox
          key={row.key}
          {...(index === 0 ? { id } : { label: `${label} ${String(index + 1)}` })}
          row={row}
          onEdit={(draft) => {
            commit(
              rows.map((other) =>
                other.key === row.key ? { key: row.key, ...draft, entry: entryFor(draft) } : other,
              ),
            );
          }}
          onLeave={() => {
            setRows((current) =>
              current.map((other) =>
                other.key === row.key ? { ...other, ...tidyDraft(other, other.entry) } : other,
              ),
            );
          }}
          {...(rows.length > 1
            ? {
                onRemove: () => {
                  commit(rows.filter((other) => other.key !== row.key));
                },
              }
            : {})}
        />
      ))}
      {last?.text.trim() !== '' && (
        <Button
          type="button"
          size="sm"
          variant="ghost"
          className="self-start"
          onClick={() => {
            commit([...rows, rowOf('', (last?.key ?? 0) + 1)]);
          }}
        >
          <Plus aria-hidden="true" />
          {t('crm.form.add')}
        </Button>
      )}
    </div>
  );
}

/** One number: the country button and the prefix, fixed, inside the same box as the text. */
function PhoneBox({
  id,
  label,
  row,
  onEdit,
  onLeave,
  onRemove,
}: {
  readonly id?: string;
  readonly label?: string;
  readonly row: Row;
  readonly onEdit: (draft: PhoneDraft) => void;
  readonly onLeave: () => void;
  readonly onRemove?: () => void;
}) {
  const { t } = useTranslation();
  const box = useId();
  const input = useRef<HTMLInputElement>(null);
  const [typing, setTyping] = useState(false);
  const invalid = !typing && row.entry !== '' && e164Phone(row.entry) === null;
  const prefix =
    row.country === undefined || isInternational(row.text)
      ? null
      : `+${getCountryCallingCode(row.country)}`;
  return (
    <div className="flex flex-col gap-1">
      <div className="flex items-center gap-1.5">
        <div
          role="presentation"
          data-slot="phone-box"
          className={cn(
            'flex min-h-[44px] min-w-0 flex-1 items-stretch rounded-md border bg-surface-3 transition-colors focus-within:ring-2',
            invalid
              ? 'border-danger focus-within:ring-danger'
              : 'border-input focus-within:ring-ring',
          )}
          onMouseDown={(event) => {
            // A tap on the box outside the number (the country, the prefix) does not take the
            // focus from it: Safari gives a tapped button none, and the box would seem left. The
            // list is portalled out, so its own taps are not the box's.
            const tapped = event.target as Node;
            if (tapped !== input.current && event.currentTarget.contains(tapped)) {
              event.preventDefault();
            }
          }}
          onFocus={() => {
            setTyping(true);
          }}
          onBlur={(event) => {
            const next = event.relatedTarget;
            // The country button and its list are the same box: the typing is not over there.
            if (
              next !== null &&
              (event.currentTarget.contains(next) ||
                next.closest(`[data-phone-countries="${box}"]`) !== null)
            ) {
              return;
            }
            setTyping(false);
            onLeave();
          }}
        >
          <CRMPhoneCountry
            country={row.country}
            box={box}
            onChoose={(country) => {
              if (country !== row.country) onEdit(chooseCountry(row, country));
            }}
            focusNumber={() => {
              const field = input.current;
              field?.focus();
              field?.setSelectionRange(field.value.length, field.value.length);
            }}
          />
          <span aria-hidden="true" className="my-2 w-px shrink-0 bg-border-strong" />
          {prefix !== null && (
            // The button says the country and its code; this is the same for the eyes.
            <span
              data-slot="phone-prefix"
              aria-hidden="true"
              className="flex shrink-0 cursor-text items-center pl-2.5 text-text-muted tabular-nums pointer-coarse:text-[16px]"
              onClick={() => input.current?.focus()}
            >
              {prefix}
            </span>
          )}
          <Input
            {...(id === undefined ? {} : { id })}
            {...(label === undefined ? {} : { 'aria-label': label })}
            ref={input}
            type="tel"
            inputMode="tel"
            autoComplete="off"
            value={row.text}
            aria-invalid={invalid}
            {...(invalid ? { 'aria-describedby': `${box}-error` } : {})}
            className={cn(
              'min-h-[42px] min-w-0 flex-1 border-0 bg-transparent focus-visible:ring-0',
              prefix === null ? 'pl-2.5' : 'pl-1.5',
            )}
            onChange={(event) => {
              const field = event.target;
              const { caret, ...draft } = typedDraft(
                row,
                field.value,
                field.selectionStart ?? field.value.length,
                defaultCountry(),
              );
              // Written here so that the caret goes where it was, not to the end.
              if (draft.text !== field.value) {
                field.value = draft.text;
                field.setSelectionRange(caret, caret);
              }
              onEdit(draft);
            }}
          />
        </div>
        {onRemove !== undefined && (
          <Button
            type="button"
            size="icon"
            variant="ghost"
            aria-label={t('crm.form.remove')}
            onClick={onRemove}
          >
            <X aria-hidden="true" />
          </Button>
        )}
      </div>
      {invalid && (
        <p id={`${box}-error`} className="text-xs text-danger">
          {t(isTwoPhones(row.entry) ? 'crm.phone.two' : 'crm.form.phoneInvalid')}
        </p>
      )}
    </div>
  );
}
