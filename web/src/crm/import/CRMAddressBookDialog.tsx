import { useState } from 'react';
import { useQuery } from '@tanstack/react-query';
import { BookUser, Search } from 'lucide-react';
import { useTranslation } from 'react-i18next';
import type { CRMSchema } from '../crmApi';
import { ToolLabel } from '../ToolLabel';
import { contactsFile, emailsInCRM, searchAddressBook, type AddressContact } from './addressBook';
import { importRows, type ImportRow } from './csvImport';
import { CRMImportSummary } from './CRMImportSummary';
import { CRMImportProgress } from './CRMImportProgress';
import { useImportRun } from './useImportRun';
import { HttpError } from '@/api/json';
import { Badge } from '@/components/ui/badge';
import { Button } from '@/components/ui/button';
import { Checkbox } from '@/components/ui/checkbox';
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog';
import { Input } from '@/components/ui/input';
import { Label } from '@/components/ui/label';

function searchError(error: unknown): string {
  return error instanceof HttpError && error.reason === 'address_book_unavailable'
    ? 'unavailable'
    : 'failed';
}

/**
 * Imports people from the person's own address book (Gofer's contacts): search it, pick the
 * contacts, and they go through the same upsert as a file's rows. A contact whose email is already
 * on a person updates that person.
 */
export function CRMAddressBookDialog({ schema }: { readonly schema: CRMSchema | undefined }) {
  const { t } = useTranslation();
  const [open, setOpen] = useState(false);
  const [text, setText] = useState('');
  const [query, setQuery] = useState('');
  const [chosen, setChosen] = useState<ReadonlySet<string>>(new Set());
  // The rows as sent: the search refreshes after the import, the summary names what was sent.
  const [sent, setSent] = useState<readonly ImportRow[]>([]);
  const { run, start, stop, reset: resetRun } = useImportRun('people');

  const found = useQuery({
    // Outside ['crm']: an import refreshes the CRM's marks below, not the address book.
    queryKey: ['address-book', query],
    queryFn: () => searchAddressBook(query),
    enabled: open && query !== '',
    retry: false,
  });
  const contacts = found.data ?? [];
  const inCRM = useQuery({
    queryKey: ['crm', 'address-book-in-crm', contacts.map((c) => c.id)],
    queryFn: () => emailsInCRM(contacts),
    enabled: contacts.length > 0,
  });
  const picked = contacts.filter((c) => chosen.has(c.id));
  const { csv, mapping } = contactsFile(picked, schema);
  const rows = importRows(csv, mapping, 'people', schema);

  function reset(next: boolean) {
    resetRun();
    setOpen(next);
    setText('');
    setQuery('');
    setChosen(new Set());
  }

  function search() {
    setQuery(text.trim());
    setChosen(new Set());
  }

  function toggle(contact: AddressContact, on: boolean) {
    const next = new Set(chosen);
    if (on) next.add(contact.id);
    else next.delete(contact.id);
    setChosen(next);
  }

  const known = (contact: AddressContact) =>
    contact.emails.some((email) => inCRM.data?.has(email.toLowerCase()) === true);
  const allChosen = contacts.length > 0 && picked.length === contacts.length;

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
        <BookUser aria-hidden="true" />
        <ToolLabel>{t('crm.addressBook.label')}</ToolLabel>
      </Button>
      <Dialog open={open} onOpenChange={reset}>
        <DialogContent className="max-w-3xl">
          <DialogHeader>
            <DialogTitle>{t('crm.addressBook.title')}</DialogTitle>
            <DialogDescription>{t('crm.addressBook.hint')}</DialogDescription>
          </DialogHeader>
          {run.state === 'idle' && (
            <>
              <form
                className="flex items-end gap-2"
                onSubmit={(event) => {
                  event.preventDefault();
                  search();
                }}
              >
                <div className="flex flex-1 flex-col gap-2">
                  <Label htmlFor="crm-address-book-query">{t('crm.addressBook.search')}</Label>
                  <Input
                    id="crm-address-book-query"
                    value={text}
                    maxLength={200}
                    placeholder={t('crm.addressBook.placeholder')}
                    onChange={(event) => {
                      setText(event.target.value);
                    }}
                  />
                </div>
                <Button type="submit" disabled={text.trim() === ''}>
                  <Search aria-hidden="true" />
                  {t('crm.addressBook.find')}
                </Button>
              </form>
              {found.isError && (
                <p role="alert" className="text-sm text-danger">
                  {t(`crm.addressBook.${searchError(found.error)}`)}
                </p>
              )}
              {found.isFetching && (
                <p role="status" className="text-sm text-text-muted">
                  {t('crm.addressBook.searching')}
                </p>
              )}
              {found.isSuccess && contacts.length === 0 && (
                <p role="status" className="text-sm text-text-muted">
                  {t('crm.addressBook.none', { query })}
                </p>
              )}
              {contacts.length > 0 && (
                <div className="max-h-80 overflow-auto rounded-md border border-border">
                  <table className="w-full text-sm">
                    <thead className="sticky top-0 bg-surface-2 text-left text-xs text-text-muted">
                      <tr>
                        <th className="w-10 px-1">
                          <Checkbox
                            aria-label={t('crm.addressBook.all')}
                            checked={allChosen}
                            onCheckedChange={(on) => {
                              setChosen(new Set(on === true ? contacts.map((c) => c.id) : []));
                            }}
                          />
                        </th>
                        <th className="px-2 py-2 font-medium">{t('crm.import.name')}</th>
                        <th className="px-2 py-2 font-medium">{t('crm.addressBook.email')}</th>
                        <th className="px-2 py-2 font-medium">{t('crm.addressBook.company')}</th>
                        <th className="px-2 py-2" />
                      </tr>
                    </thead>
                    <tbody>
                      {contacts.map((contact) => (
                        <tr key={contact.id} className="border-t border-border">
                          <td className="px-1">
                            <Checkbox
                              aria-label={contact.name}
                              checked={chosen.has(contact.id)}
                              onCheckedChange={(on) => {
                                toggle(contact, on === true);
                              }}
                            />
                          </td>
                          <td className="px-2 py-1.5 font-medium text-text">{contact.name}</td>
                          <td className="max-w-56 truncate px-2 py-1.5 text-text-muted">
                            {contact.emails[0] ?? ''}
                          </td>
                          <td className="max-w-40 truncate px-2 py-1.5 text-text-muted">
                            {contact.organization}
                          </td>
                          <td className="px-2 py-1.5 text-right">
                            {known(contact) ? (
                              <Badge variant="info">{t('crm.addressBook.inCRM')}</Badge>
                            ) : (
                              contact.emails.length === 0 && (
                                <Badge variant="warning" title={t('crm.addressBook.noEmailHint')}>
                                  {t('crm.addressBook.noEmail')}
                                </Badge>
                              )
                            )}
                          </td>
                        </tr>
                      ))}
                    </tbody>
                  </table>
                </div>
              )}
              <DialogFooter>
                <Button
                  type="button"
                  disabled={picked.length === 0}
                  onClick={() => {
                    setSent(rows);
                    void start(rows);
                  }}
                >
                  {t('crm.addressBook.start', { count: picked.length })}
                </Button>
              </DialogFooter>
            </>
          )}
          {run.state === 'run' && <CRMImportProgress progress={run.progress} onStop={stop} />}
          {run.state === 'done' && (
            <>
              <CRMImportSummary entity="people" result={run.result} rows={sent} />
              <DialogFooter>
                <Button
                  type="button"
                  onClick={() => {
                    reset(false);
                  }}
                >
                  {t('crm.import.done')}
                </Button>
              </DialogFooter>
            </>
          )}
        </DialogContent>
      </Dialog>
    </>
  );
}
