import { useId, type ReactNode, type Ref } from 'react';
import { Check, ChevronDown, ChevronRight, type LucideIcon } from 'lucide-react';
import { useTranslation } from 'react-i18next';
import { Spinner } from '@/components/Spinner';
import {
  Item,
  ItemActions,
  ItemContent,
  ItemDescription,
  ItemMedia,
  ItemTitle,
} from '@/components/ui/item';
import { Switch } from '@/components/ui/switch';
import { cn } from '@/lib/utils';

// The rows every settings page is made of, over shadcn's item. A card draws the lines between what
// it holds, so a row that draws nothing leaves none behind.

const LINES = 'divide-y divide-border';

interface SettingsCardProps {
  readonly title?: string;
  readonly children: ReactNode;
}

export function SettingsCard({ title, children }: SettingsCardProps) {
  const titleId = useId();
  return (
    <section
      aria-labelledby={title === undefined ? undefined : titleId}
      className="flex flex-col gap-2"
    >
      {title === undefined ? null : (
        <h2 id={titleId} className="px-3 text-[0.9rem] font-medium text-text-faint">
          {title}
        </h2>
      )}
      <div className={cn('overflow-hidden rounded-lg border border-border bg-surface', LINES)}>
        {children}
      </div>
    </section>
  );
}

function RowText({
  id,
  label,
  hint,
}: {
  readonly id: string;
  readonly label: string;
  readonly hint: string | undefined;
}) {
  return (
    // As wide as the label's longest word at least: the value gives way first.
    <ItemContent className="min-w-min">
      <ItemTitle id={`${id}-label`}>{label}</ItemTitle>
      {hint === undefined ? null : (
        <ItemDescription id={`${id}-hint`} className="wrap-anywhere">
          {hint}
        </ItemDescription>
      )}
    </ItemContent>
  );
}

function RowValue({ id, children }: { readonly id?: string; readonly children: ReactNode }) {
  return (
    <span id={id} className="max-w-[48%] min-w-0 text-right break-words text-text-faint">
      {children}
    </span>
  );
}

interface LinkRowProps {
  /** For who sends the focus back to the row. */
  readonly id?: string;
  readonly icon?: LucideIcon;
  readonly label: string;
  readonly hint?: string;
  readonly value?: ReactNode;
  /** Given by a list that stays beside its pages on a desktop, where the open one is marked. */
  readonly current?: boolean;
  /** It leads nowhere yet, and keeps its place. */
  readonly disabled?: boolean;
  readonly onOpen: () => void;
}

export function LinkRow({
  id,
  icon: Icon,
  label,
  hint,
  value,
  current,
  disabled = false,
  onOpen,
}: LinkRowProps) {
  const textId = useId();
  const describedBy = [
    hint === undefined ? '' : `${textId}-hint`,
    value === undefined ? '' : `${textId}-value`,
  ]
    .join(' ')
    .trim();
  return (
    <Item
      asChild
      className={cn(
        'cursor-pointer transition-colors hover:bg-surface-2 disabled:pointer-events-none disabled:opacity-50',
        current !== undefined &&
          'md:min-h-[46px] md:rounded-md md:px-3 md:py-1.5 aria-[current=page]:bg-surface-2',
      )}
    >
      <button
        id={id}
        type="button"
        disabled={disabled}
        aria-current={current === true ? 'page' : undefined}
        aria-labelledby={`${textId}-label`}
        aria-describedby={describedBy === '' ? undefined : describedBy}
        onClick={onOpen}
      >
        {Icon === undefined ? null : (
          <ItemMedia>
            <Icon aria-hidden="true" />
          </ItemMedia>
        )}
        <RowText id={textId} label={label} hint={hint} />
        {value === undefined ? null : <RowValue id={`${textId}-value`}>{value}</RowValue>}
        <ChevronRight
          aria-hidden="true"
          className={cn(
            'size-[1.125rem] shrink-0 text-text-faint',
            current !== undefined && 'md:hidden',
          )}
        />
      </button>
    </Item>
  );
}

interface SwitchRowProps {
  readonly label: string;
  readonly hint?: string;
  readonly checked: boolean;
  /** A change is on its way to who keeps it. */
  readonly busy?: boolean;
  readonly disabled?: boolean;
  readonly error?: string | undefined;
  readonly onChange: (next: boolean) => void;
  readonly switchRef?: Ref<HTMLButtonElement>;
}

export function SwitchRow({
  label,
  hint,
  checked,
  busy = false,
  disabled = false,
  error,
  onChange,
  switchRef,
}: SwitchRowProps) {
  const id = useId();
  return (
    <div>
      <Item asChild className="cursor-pointer has-disabled:cursor-default">
        <label htmlFor={id}>
          <RowText id={id} label={label} hint={hint} />
          <ItemActions>
            {busy ? <Spinner /> : null}
            <Switch
              id={id}
              ref={switchRef}
              size="lg"
              aria-labelledby={`${id}-label`}
              aria-describedby={hint === undefined ? undefined : `${id}-hint`}
              checked={checked}
              disabled={busy || disabled}
              onCheckedChange={onChange}
              className="data-[state=checked]:bg-info"
            />
          </ItemActions>
        </label>
      </Item>
      {error === undefined ? null : (
        <p role="alert" className="px-4 pb-3 text-[0.9rem] text-danger">
          {error}
        </p>
      )}
    </div>
  );
}

interface ChoiceRowsProps<T extends string> {
  readonly label: string;
  readonly value: T;
  readonly options: readonly { readonly value: T; readonly label: string }[];
  readonly onChange: (next: T) => void;
}

export function ChoiceRows<T extends string>({
  label,
  value,
  options,
  onChange,
}: ChoiceRowsProps<T>) {
  const name = useId();
  return (
    <div role="radiogroup" aria-label={label} className={LINES}>
      {options.map((option) => (
        <Item
          key={option.value}
          asChild
          className="relative cursor-pointer transition-colors hover:bg-surface-2 has-focus-visible:ring-2 has-focus-visible:ring-ring has-focus-visible:ring-inset"
        >
          <label>
            <input
              type="radio"
              name={name}
              value={option.value}
              checked={option.value === value}
              onChange={() => {
                onChange(option.value);
              }}
              className="sr-only"
            />
            <ItemContent>{option.label}</ItemContent>
            {option.value === value ? (
              <Check aria-hidden="true" className="size-[1.375rem] shrink-0 text-info" />
            ) : null}
          </label>
        </Item>
      ))}
    </div>
  );
}

interface ValueRowProps {
  readonly label: string;
  readonly hint?: string;
  readonly value: ReactNode;
}

export function ValueRow({ label, hint, value }: ValueRowProps) {
  const id = useId();
  return (
    <Item>
      <RowText id={id} label={label} hint={hint} />
      <RowValue>{value}</RowValue>
    </Item>
  );
}

interface ActionRowProps {
  readonly label: string;
  readonly hint?: string;
  readonly children: ReactNode;
}

export function ActionRow({ label, hint, children }: ActionRowProps) {
  const id = useId();
  return (
    <Item className="flex-wrap">
      <RowText id={id} label={label} hint={hint} />
      <ItemActions>{children}</ItemActions>
    </Item>
  );
}

/** A row that opens onto the rows under it, closed until it is asked for. */
export function DetailsRow({
  label,
  hint,
  children,
}: {
  readonly label: string;
  readonly hint?: string;
  readonly children: ReactNode;
}) {
  const id = useId();
  return (
    <details className="group/details">
      <Item asChild className="cursor-pointer list-none [&::-webkit-details-marker]:hidden">
        <summary>
          <RowText id={id} label={label} hint={hint} />
          <ChevronDown
            aria-hidden="true"
            className="size-[1.125rem] shrink-0 text-text-faint transition-transform group-open/details:rotate-180 motion-reduce:transition-none"
          />
        </summary>
      </Item>
      <div className={cn('border-t border-border', LINES)}>{children}</div>
    </details>
  );
}

/** What only a technician looks for. */
export function TechnicalDetails({ children }: { readonly children: ReactNode }) {
  const { t } = useTranslation();
  return <DetailsRow label={t('settings.technical')}>{children}</DetailsRow>;
}
