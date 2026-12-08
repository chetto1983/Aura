import { useState } from 'react';
import { useQuery } from '@tanstack/react-query';
import { Search } from 'lucide-react';
import { useTranslation } from 'react-i18next';
import type { CRMEntity, CRMKind } from './crmApi';
import { crmErrorText } from './crmModel';
import { searchCRM, type CRMSearchHit } from './crmSearch';
import { useOpenOwner } from './useOpenOwner';
import { useSettled } from './useSettled';
import { Button } from '@/components/ui/button';
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog';
import { Input } from '@/components/ui/input';

/** The order the hits are grouped in. */
const GROUPS: readonly CRMKind[] = ['people', 'companies', 'opportunities', 'tasks', 'notes'];

/** One box for every record, through Relaticle's own search: names, emails, phones, note bodies
 * and task descriptions. A person, a company or a deal opens its panel; a task or a note opens
 * the record it belongs to. */
export function CRMGlobalSearch({
  onOpen,
}: {
  readonly onOpen: (entity: CRMEntity, id: string) => void;
}) {
  const { t } = useTranslation();
  const [open, setOpen] = useState(false);
  return (
    <>
      <Button
        type="button"
        size="sm"
        variant="outline"
        onClick={() => {
          setOpen(true);
        }}
      >
        <Search aria-hidden="true" />
        {t('crm.find.open')}
      </Button>
      <Dialog open={open} onOpenChange={setOpen}>
        <DialogContent className="max-h-[80dvh] sm:max-w-lg">
          <DialogHeader>
            <DialogTitle>{t('crm.find.title')}</DialogTitle>
            <DialogDescription>{t('crm.find.description')}</DialogDescription>
          </DialogHeader>
          {open && (
            <SearchBox
              onOpen={(entity, id) => {
                setOpen(false);
                onOpen(entity, id);
              }}
            />
          )}
        </DialogContent>
      </Dialog>
    </>
  );
}

function SearchBox({ onOpen }: { readonly onOpen: (entity: CRMEntity, id: string) => void }) {
  const { t } = useTranslation();
  const [text, setText] = useState('');
  const settled = useSettled(text.trim());
  const found = useQuery({
    queryKey: ['crm', 'search', settled],
    queryFn: ({ signal }) => searchCRM(settled, signal),
    enabled: settled !== '',
    retry: false,
  });
  // A task or a note has no panel of its own: its first person, company or deal opens.
  const owner = useOpenOwner(onOpen);

  function choose(hit: CRMSearchHit) {
    if (hit.entity === 'tasks' || hit.entity === 'notes')
      owner.mutate({ ...hit, entity: hit.entity });
    else onOpen(hit.entity, hit.id);
  }

  const hits = found.data?.results ?? [];
  return (
    <div className="grid min-h-0 gap-3">
      <Input
        type="search"
        value={text}
        aria-label={t('crm.find.label')}
        placeholder={t('crm.find.placeholder')}
        onChange={(event) => {
          setText(event.target.value);
        }}
      />
      {found.isError && (
        <p role="alert" className="text-sm text-danger">
          {crmErrorText(found.error, t)}
        </p>
      )}
      {owner.isError && (
        <p role="alert" className="text-sm text-danger">
          {crmErrorText(owner.error, t)}
        </p>
      )}
      {owner.data === null && (
        <p role="status" className="text-sm text-text-muted">
          {t('crm.find.unlinked')}
        </p>
      )}
      {found.data !== undefined && hits.length === 0 && (
        <p role="status" className="text-sm text-text-muted">
          {t('crm.find.none', { text: settled })}
        </p>
      )}
      <div className="grid max-h-[50dvh] gap-3 overflow-y-auto">
        {GROUPS.map((entity) => {
          const group = hits.filter((hit) => hit.entity === entity);
          if (group.length === 0) return null;
          return (
            <section
              key={entity}
              aria-label={t(`crm.find.groups.${entity}`)}
              className="grid gap-1"
            >
              <h3 className="text-xs font-medium tracking-wide text-text-muted uppercase">
                {t(`crm.find.groups.${entity}`)}
              </h3>
              <ul className="grid gap-0.5">
                {group.map((hit) => (
                  <li key={hit.id}>
                    <button
                      type="button"
                      className="w-full rounded-md px-2 py-1.5 text-left text-sm text-text hover:bg-surface-3 focus-visible:bg-surface-3 focus-visible:outline-none"
                      disabled={owner.isPending}
                      onClick={() => {
                        choose(hit);
                      }}
                    >
                      <span className="block">{hit.title}</span>{' '}
                      {hit.subtitle !== undefined && (
                        <span className="block text-xs text-text-muted">{hit.subtitle}</span>
                      )}
                    </button>
                  </li>
                ))}
              </ul>
            </section>
          );
        })}
      </div>
      {found.data?.truncated === true && (
        <p className="text-xs text-text-muted">{t('crm.find.more')}</p>
      )}
    </div>
  );
}
