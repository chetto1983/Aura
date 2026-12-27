import { useId, type ReactNode, type Ref } from 'react';
import { Check, ChevronDown, ChevronRight, type LucideIcon } from 'lucide-react';
import { useTranslation } from 'react-i18next';
import { Link } from 'react-router';
import { Spinner } from '@/components/Spinner';
import { Alert, AlertDescription } from '@/components/ui/alert';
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
const PRESSABLE = 'cursor-pointer transition-colors hover:bg-surface-2';

interface SettingsCardProps {
  readonly title?: string;
  /** What holds for the whole card, said under it. */
  readonly hint?: string;
  /** For who brings the person to the card: it then takes the focus. */
  readonly cardRef?: Ref<HTMLElement>;
  readonly children: ReactNode;
}

export function SettingsCard({ title, hint, cardRef, children }: SettingsCardProps) {
  const titleId = useId();
  return (
    <section
      ref={cardRef}
      tabIndex={cardRef === undefined ? undefined : -1}
      aria-labelledby={title === undefined ? undefined : titleId}
      className={cn(
        'flex flex-col gap-2',
        cardRef !== undefined &&
          'rounded-lg outline-none focus-visible:ring-2 focus-visible:ring-ring',
      )}
    >
      {title === undefined ? null : (
        <h2 id={titleId} className="px-3 text-[0.9rem] font-medium text-text-faint">
          {title}
        </h2>
      )}
      <div className={cn('overflow-hidden rounded-lg border border-border bg-surface', LINES)}>
        {children}
      </div>
      {hint === undefined ? null : <p className="px-3 text-[0.9rem] text-text-faint">{hint}</p>}
    </section>
  );
}

function RowText({
  id,
  label,
  hint,
  data = false,
  long = data,
}: {
  readonly id: string;
  readonly label: string;
  readonly hint: string | undefined;
  /** The label is a name the server holds, which may have no space to break at. */
  readonly data?: boolean;
  /** It may be as long without being shown as data. */
  readonly long?: boolean;
}) {
  return (
    // Our own words are as wide as their longest at least, so the value gives way first. A name
    // instead takes a line of its own before it is squeezed by what is beside it.
    <ItemContent className={long ? 'flex-[1_1_12rem]' : 'min-w-min'}>
      <ItemTitle id={`${id}-label`} className={cn(data && 'font-mono', long && 'wrap-anywhere')}>
        {label}
      </ItemTitle>
      {hint === undefined ? null : (
        <ItemDescription id={`${id}-hint`} className="wrap-anywhere">
          {hint}
        </ItemDescription>
      )}
    </ItemContent>
  );
}

// Never narrower than its longest word, so ours are not broken: a value that is a name wraps
// itself (`wrap-anywhere`).
function RowValue({ id, children }: { readonly id?: string; readonly children: ReactNode }) {
  return (
    <span
      id={id}
      data-slot="item-value"
      className="max-w-[48%] min-w-min text-right text-text-faint"
    >
      {children}
    </span>
  );
}

interface LinkRowProps {
  /** For who sends the focus back to the row. */
  readonly id?: string;
  readonly icon?: LucideIcon;
  readonly label: string;
  /** The label comes from elsewhere and may have no space to break at. */
  readonly longLabel?: boolean;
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
  longLabel = false,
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
        PRESSABLE,
        'disabled:pointer-events-none disabled:opacity-50',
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
        <RowText id={textId} label={label} hint={hint} long={longLabel} />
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
  readonly options: readonly {
    readonly value: T;
    readonly label: string;
    readonly disabled?: boolean;
  }[];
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
          className={cn(
            PRESSABLE,
            'relative has-focus-visible:ring-2 has-focus-visible:ring-ring has-focus-visible:ring-inset',
            'has-disabled:cursor-default has-disabled:opacity-50',
          )}
        >
          <label>
            <input
              type="radio"
              name={name}
              value={option.value}
              checked={option.value === value}
              disabled={option.disabled === true}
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

/** A sentence in a row of its own: an empty list, or what a card is about and where it stands. */
export function TextRow({
  value,
  children,
}: {
  readonly value?: ReactNode;
  readonly children: ReactNode;
}) {
  return (
    <Item>
      <ItemContent>{children}</ItemContent>
      {value === undefined ? null : <RowValue>{value}</RowValue>}
    </Item>
  );
}

/** What a card holds that is not a row, with a row's room around it. */
export function CardBlock({ children }: { readonly children: ReactNode }) {
  return <div className="flex flex-col gap-3 px-4 py-3">{children}</div>;
}

/** A failure said inside a card, which has the border already. The wrapper keeps the card's line
 * between its rows. */
export function CardAlert({ children }: { readonly children: ReactNode }) {
  return (
    <div>
      <Alert variant="destructive" className="border-0">
        <AlertDescription>{children}</AlertDescription>
      </Alert>
    </div>
  );
}

const ICON_TONES = { danger: 'text-danger', accent: 'text-accent-text' } as const;

interface ActionRowProps {
  readonly label: string;
  readonly hint?: string;
  readonly icon?: LucideIcon;
  /** Set where the icon tells the rows apart. */
  readonly iconTone?: keyof typeof ICON_TONES;
  /** The label is a name the server holds. */
  readonly data?: boolean;
  readonly children: ReactNode;
}

export function ActionRow({
  label,
  hint,
  icon: Icon,
  iconTone,
  data = false,
  children,
}: ActionRowProps) {
  const id = useId();
  return (
    <Item className="flex-wrap">
      {Icon === undefined ? null : (
        <ItemMedia className={iconTone === undefined ? undefined : ICON_TONES[iconTone]}>
          <Icon aria-hidden="true" />
        </ItemMedia>
      )}
      <RowText id={id} label={label} hint={hint} data={data} />
      <ItemActions className="ml-auto">{children}</ItemActions>
    </Item>
  );
}

/** A row that is its own button: what can be done about the card it closes. */
export function PressRow({
  label,
  tone,
  busy = false,
  disabled = false,
  onPress,
}: {
  readonly label: string;
  readonly tone?: 'danger';
  readonly busy?: boolean;
  readonly disabled?: boolean;
  readonly onPress: () => void;
}) {
  return (
    <Item
      asChild
      className={cn(
        PRESSABLE,
        'font-medium disabled:pointer-events-none disabled:opacity-50',
        tone === 'danger' ? 'text-danger' : 'text-accent-text',
      )}
    >
      <button
        type="button"
        disabled={busy || disabled}
        aria-busy={busy || undefined}
        onClick={onPress}
      >
        <ItemContent>{label}</ItemContent>
        {busy ? <Spinner /> : null}
      </button>
    </Item>
  );
}

/** A row that leads to another page of the cockpit, by its address. */
export function AnchorRow({
  label,
  hint,
  to,
}: {
  readonly label: string;
  readonly hint?: string;
  readonly to: string;
}) {
  const id = useId();
  return (
    <Item asChild className={PRESSABLE}>
      <Link
        to={to}
        aria-labelledby={`${id}-label`}
        aria-describedby={hint === undefined ? undefined : `${id}-hint`}
      >
        <RowText id={id} label={label} hint={hint} />
        <ChevronRight aria-hidden="true" className="size-[1.125rem] shrink-0 text-text-faint" />
      </Link>
    </Item>
  );
}

/** A row that opens onto the rows under it, closed until it is asked for. */
export function DetailsRow({
  label,
  hint,
  value,
  detailsRef,
  children,
}: {
  readonly label: string;
  readonly hint?: string | undefined;
  /** How things stand inside, said without opening. */
  readonly value?: ReactNode;
  /** For who opens it from elsewhere on the page. */
  readonly detailsRef?: Ref<HTMLDetailsElement> | undefined;
  readonly children: ReactNode;
}) {
  const id = useId();
  return (
    <details ref={detailsRef} className="group/details">
      <Item asChild className="cursor-pointer list-none [&::-webkit-details-marker]:hidden">
        <summary>
          <RowText id={id} label={label} hint={hint} />
          {value === undefined ? null : <RowValue>{value}</RowValue>}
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

/** The card for what only a technician looks for, on whichever page has some. */
export function TechnicalDetailsCard({
  hint,
  value,
  detailsRef,
  children,
}: {
  readonly hint?: string;
  readonly value?: ReactNode;
  readonly detailsRef?: Ref<HTMLDetailsElement>;
  readonly children: ReactNode;
}) {
  const { t } = useTranslation();
  return (
    <SettingsCard>
      <DetailsRow label={t('settings.technical')} hint={hint} value={value} detailsRef={detailsRef}>
        {children}
      </DetailsRow>
    </SettingsCard>
  );
}
