import { useEffect, useId, useRef, useState } from 'react';
import { useQueryClient } from '@tanstack/react-query';
import { ChevronDown, Plus } from 'lucide-react';
import { useTranslation } from 'react-i18next';
import { saveLabel, errorMessage, type Label, type LabelKind } from './documentsApi';
import { useCapabilities } from '@/admin/useAdmin';
import { Button } from '@/components/ui/button';
import { Popover, PopoverContent, PopoverTrigger } from '@/components/ui/popover';
import {
  Command,
  CommandInput,
  CommandList,
  CommandItem,
  CommandEmpty,
} from '@/components/ui/command';
import { cn } from '@/lib/utils';
import { usePhoneShell } from '@/shell/breakpoints';
import { Drawer } from '@/shell/Drawer';

interface Props {
  readonly kind: LabelKind;
  readonly labels: readonly Label[];
  readonly value: string;
  readonly name: string;
  readonly currentName?: string;
  readonly disabled: boolean;
  readonly className?: string;
  readonly onValueChange: (id: string) => void;
}
/** The sheet scrolls, and the box to search in stays at its top. */
const IN_SHEET =
  'h-auto overflow-visible rounded-none bg-surface *:data-[slot=command-input-wrapper]:sticky *:data-[slot=command-input-wrapper]:top-0 *:data-[slot=command-input-wrapper]:z-1 *:data-[slot=command-input-wrapper]:h-12 *:data-[slot=command-input-wrapper]:border-border *:data-[slot=command-input-wrapper]:bg-surface';

/** The row that takes the value away, when nothing is typed. */
const NONE = 'no-label';

/** A row a finger hits on a phone. */
const ROW = 'max-md:min-h-12 max-md:px-3 max-md:text-[0.95rem]';

export function DocumentLabelPicker({
  kind,
  labels,
  value,
  name,
  currentName,
  disabled,
  className,
  onValueChange,
}: Props) {
  const { t } = useTranslation();
  const { identityId } = useCapabilities();
  const phone = usePhoneShell();
  const client = useQueryClient();
  const listId = useId();
  const [open, setOpen] = useState(false);
  const [search, setSearch] = useState('');
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState('');
  const callback = useRef(onValueChange);
  const lifetime = useRef<AbortController | null>(null);
  useEffect(() => {
    callback.current = onValueChange;
  }, [onValueChange]);
  useEffect(() => {
    const controller = new AbortController();
    lifetime.current = controller;
    return () => {
      controller.abort();
    };
  }, [identityId]);
  const select = (id: string) => {
    callback.current(id);
    setOpen(false);
    setSearch('');
  };
  const create = async () => {
    const signal = lifetime.current?.signal;
    if (!signal || signal.aborted || busy || !search.trim()) return;
    const active = () => !signal.aborted;
    setBusy(true);
    setError('');
    try {
      const result = await saveLabel(
        {
          kind,
          name: search.trim(),
          match_algorithm: 'none',
          match_pattern: '',
          case_insensitive: true,
        },
        undefined,
        signal,
      );
      if (!active()) return;
      const key = ['documents-labels', kind, identityId];
      client.setQueryData<readonly Label[]>(key, (old) => [...(old ?? []), result.label]);
      select(result.label.id);
      void client.invalidateQueries({ queryKey: key });
    } catch (err) {
      if (active()) setError(errorMessage(err));
    } finally {
      if (active()) setBusy(false);
    }
  };
  const typed = search.trim().toLocaleLowerCase();
  const found = labels.filter((label) => label.name.toLocaleLowerCase().includes(typed));
  const exists = labels.some((label) => label.name.toLocaleLowerCase() === typed);
  const hint = t(`documents.detail.searchLabel.${kind}`);
  const opener = (
    <Button
      role="combobox"
      aria-controls={listId}
      aria-haspopup="dialog"
      aria-label={name}
      aria-expanded={open}
      onClick={
        phone
          ? () => {
              setOpen(true);
            }
          : undefined
      }
      variant={kind === 'tag' ? 'ghost' : 'outline'}
      size={kind === 'tag' ? 'icon' : 'default'}
      disabled={disabled || busy}
      className={cn('justify-between', className)}
    >
      {kind === 'tag' ? (
        <Plus aria-hidden="true" className="mx-auto text-text-faint" />
      ) : (
        <>
          <span className="min-w-0 truncate">
            {labels.find((label) => label.id === value)?.name ??
              (value ? currentName : t('documents.detail.none'))}
          </span>
          <ChevronDown aria-hidden="true" className="text-text-faint" />
        </>
      )}
    </Button>
  );
  const choices = (
    <>
      <Command
        shouldFilter={false}
        label={hint}
        // Opening, the highlight stands on what the field holds, so Enter changes nothing.
        {...(kind === 'tag' ? {} : { defaultValue: value || NONE })}
        className={cn(phone && IN_SHEET)}
      >
        <CommandInput
          aria-label={hint}
          placeholder={hint}
          value={search}
          onValueChange={setSearch}
          disabled={busy}
          className={cn(phone && 'h-12')}
        />
        <CommandList label={name} className={cn(phone && 'max-h-none overflow-visible p-2')}>
          <CommandEmpty>{t('documents.lists.empty')}</CommandEmpty>
          {/* Enter takes the first row: with text typed that is a name, never the empty one. */}
          {kind !== 'tag' && typed === '' && (
            <CommandItem
              className={ROW}
              value={NONE}
              onSelect={() => {
                select('');
              }}
            >
              {t('documents.detail.none')}
            </CommandItem>
          )}
          {found.map((label) => (
            <CommandItem
              className={ROW}
              key={label.id}
              value={label.id}
              disabled={busy}
              onSelect={() => {
                select(label.id);
              }}
            >
              {label.name}
            </CommandItem>
          ))}
          {typed !== '' && !exists && (
            <CommandItem
              className={ROW}
              value="create-new-label"
              disabled={busy}
              onSelect={() => {
                void create();
              }}
            >
              {t('documents.detail.createLabel', { name: search.trim() })}
            </CommandItem>
          )}
        </CommandList>
      </Command>
      {error && (
        <p role="alert" className="p-3 text-sm text-danger">
          {error}
        </p>
      )}
    </>
  );
  // A phone has no room for a list between its field and the keyboard.
  if (phone)
    return (
      <>
        {opener}
        <Drawer
          open={open}
          side="bottom"
          tall
          title={name}
          onClose={() => {
            setOpen(false);
            setSearch('');
          }}
        >
          <div id={listId}>{choices}</div>
        </Drawer>
      </>
    );
  return (
    <Popover open={open} onOpenChange={setOpen}>
      <PopoverTrigger asChild>{opener}</PopoverTrigger>
      <PopoverContent id={listId} aria-label={name} className="w-80 p-0" align="start">
        {choices}
      </PopoverContent>
    </Popover>
  );
}
