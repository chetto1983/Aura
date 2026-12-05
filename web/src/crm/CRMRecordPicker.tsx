import { useEffect, useState } from 'react';
import { useQuery } from '@tanstack/react-query';
import { Building2, ChevronsUpDown, UserRound } from 'lucide-react';
import { useTranslation } from 'react-i18next';
import { fetchCRMList, type CRMRelated } from './crmApi';
import { Button } from '@/components/ui/button';
import {
  Command,
  CommandEmpty,
  CommandInput,
  CommandItem,
  CommandList,
} from '@/components/ui/command';
import { Popover, PopoverContent, PopoverTrigger } from '@/components/ui/popover';

const SEARCH_DELAY_MS = 250;

/** The entities a form links a record to: a company, or a person as a deal's contact. */
export type PickedEntity = 'companies' | 'people';

const ICONS = { companies: Building2, people: UserRound } as const;

interface Props {
  readonly id: string;
  readonly entity: PickedEntity;
  readonly value: CRMRelated | null;
  readonly onChange: (record: CRMRelated) => void;
}

/** A linked record, picked from the CRM by a search on its name, as Atomic CRM's reference
 * autocomplete does. The search runs on the server: the list holds a page at most. */
export function CRMRecordPicker({ id, entity, value, onChange }: Props) {
  const { t } = useTranslation();
  const [open, setOpen] = useState(false);
  const [search, setSearch] = useState('');
  const [q, setQ] = useState('');
  useEffect(() => {
    const timer = setTimeout(() => {
      setQ(search);
    }, SEARCH_DELAY_MS);
    return () => {
      clearTimeout(timer);
    };
  }, [search]);
  const found = useQuery({
    queryKey: ['crm', entity, 'pick', q],
    queryFn: () => fetchCRMList(entity, { q, sort: 'name', include: [] }),
    enabled: open,
    retry: false,
  });
  const Icon = ICONS[entity];
  return (
    <Popover open={open} onOpenChange={setOpen}>
      <PopoverTrigger asChild>
        <Button
          id={id}
          type="button"
          variant="outline"
          className="w-full justify-between font-normal"
        >
          <span className="flex min-w-0 items-center gap-2">
            <Icon aria-hidden="true" className="size-4 text-text-muted" />
            <span className="truncate">{value?.name ?? t(`crm.form.pick.${entity}`)}</span>
          </span>
          <ChevronsUpDown aria-hidden="true" className="size-4 text-text-muted" />
        </Button>
      </PopoverTrigger>
      <PopoverContent align="start" className="w-(--radix-popover-trigger-width) p-0">
        <Command shouldFilter={false}>
          <CommandInput
            value={search}
            onValueChange={setSearch}
            placeholder={t(`crm.form.search.${entity}`)}
          />
          <CommandList>
            <CommandEmpty>
              {found.isPending ? t('crm.loading') : t(`crm.form.none.${entity}`)}
            </CommandEmpty>
            {found.data?.items.map((record) => (
              <CommandItem
                key={record.id}
                value={record.id}
                onSelect={() => {
                  onChange({ id: record.id, name: record.attributes.name });
                  setOpen(false);
                }}
              >
                {record.attributes.name}
              </CommandItem>
            ))}
          </CommandList>
        </Command>
      </PopoverContent>
    </Popover>
  );
}
