import { useEffect, useState } from 'react';
import { useQuery } from '@tanstack/react-query';
import { Building2, ChevronsUpDown } from 'lucide-react';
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

interface Props {
  readonly id: string;
  readonly value: CRMRelated | null;
  readonly onChange: (company: CRMRelated) => void;
}

/** A person's company, picked from the CRM by a search on its name, as Atomic CRM's company
 * autocomplete does. The search runs on the server: the list holds a page at most. */
export function CRMCompanyPicker({ id, value, onChange }: Props) {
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
  const companies = useQuery({
    queryKey: ['crm', 'companies', 'pick', q],
    queryFn: () => fetchCRMList('companies', { q, sort: 'name', include: [] }),
    enabled: open,
    retry: false,
  });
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
            <Building2 aria-hidden="true" className="size-4 text-text-muted" />
            <span className="truncate">{value?.name ?? t('crm.form.pickCompany')}</span>
          </span>
          <ChevronsUpDown aria-hidden="true" className="size-4 text-text-muted" />
        </Button>
      </PopoverTrigger>
      <PopoverContent align="start" className="w-(--radix-popover-trigger-width) p-0">
        <Command shouldFilter={false}>
          <CommandInput
            value={search}
            onValueChange={setSearch}
            placeholder={t('crm.form.searchCompany')}
          />
          <CommandList>
            <CommandEmpty>
              {companies.isPending ? t('crm.loading') : t('crm.form.noCompany')}
            </CommandEmpty>
            {companies.data?.items.map((company) => (
              <CommandItem
                key={company.id}
                value={company.id}
                onSelect={() => {
                  onChange({ id: company.id, name: company.attributes.name });
                  setOpen(false);
                }}
              >
                {company.attributes.name}
              </CommandItem>
            ))}
          </CommandList>
        </Command>
      </PopoverContent>
    </Popover>
  );
}
