import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { act, fireEvent, render, screen, within } from '@testing-library/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import type { CRMSchema } from '../crmApi';
import type { AddressContact } from './addressBook';
import { CRMAddressBookDialog } from './CRMAddressBookDialog';
import i18n from '@/i18n/i18n';

const disabled = (element: HTMLElement) => (element as HTMLButtonElement).disabled;

const SCHEMA: CRMSchema = {
  custom_fields: {
    emails: { name: 'Email', type: 'email' },
    job_title: { name: 'Qualifica', type: 'text' },
  },
};

const CONTACTS: AddressContact[] = [
  {
    id: 'c1',
    name: 'Rubrica Uno',
    emails: ['rubrica.uno@aura.test'],
    phones: [],
    organization: '',
    title: 'Buyer',
  },
  {
    id: 'c2',
    name: 'Rubrica Senza Email',
    emails: [],
    phones: [],
    organization: '',
    title: '',
  },
  {
    id: 'c3',
    name: 'Rubrica Tre',
    emails: ['tre@aura.test'],
    phones: [],
    organization: '',
    title: '',
  },
];

interface Sent {
  readonly path: string;
  readonly body: unknown;
}

/** The daemon: the address book answers `book`, the CRM holds rubrica.uno, a write answers 201
 * (the upsert of rubrica.uno 200), the create of Rubrica Senza Email 422. */
function stubDaemon(book: { status: number; body: unknown }) {
  const sent: Sent[] = [];
  vi.stubGlobal(
    'fetch',
    vi.fn((input: RequestInfo | URL, init?: RequestInit) => {
      const url = new URL(
        typeof input === 'string' ? input : input instanceof URL ? input.href : input.url,
        'http://cockpit',
      );
      const json = (status: number, payload: unknown) =>
        Promise.resolve(new Response(JSON.stringify(payload), { status }));
      if (url.pathname === '/api/crm/address-book') {
        sent.push({ path: `${url.pathname}?q=${url.searchParams.get('q') ?? ''}`, body: null });
        return json(book.status, book.body);
      }
      if ((init?.method ?? 'GET') === 'GET') {
        return json(200, {
          items: [
            {
              id: 'p1',
              attributes: {
                name: 'Rubrica Uno',
                custom_fields: { emails: [{ id: 'e', label: 'rubrica.uno@aura.test' }] },
              },
            },
          ],
          page: 1,
          per_page: 25,
          total: 1,
          has_more: false,
        });
      }
      const body: unknown = JSON.parse(typeof init?.body === 'string' ? init.body : 'null');
      sent.push({ path: url.pathname, body });
      if (url.pathname === '/api/crm/people')
        return json(422, { error: 'crm_refused', message: 'Il nome è troppo lungo.' });
      const update = (body as { match?: string }).match === 'rubrica.uno@aura.test';
      return json(update ? 200 : 201, { data: { id: 'p' } });
    }),
  );
  return sent;
}

function open() {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  render(
    <QueryClientProvider client={client}>
      <CRMAddressBookDialog schema={SCHEMA} />
    </QueryClientProvider>,
  );
  fireEvent.click(screen.getByRole('button', { name: 'Dalla rubrica' }));
  return screen.getByRole('dialog');
}

function search(dialog: HTMLElement, text: string) {
  fireEvent.change(within(dialog).getByLabelText('Cerca nella rubrica'), {
    target: { value: text },
  });
  fireEvent.click(within(dialog).getByRole('button', { name: 'Cerca' }));
}

beforeEach(async () => {
  await act(() => i18n.changeLanguage('it'));
});

afterEach(() => {
  vi.unstubAllGlobals();
});

describe('CRMAddressBookDialog', () => {
  it('finds contacts, marks the ones in the CRM, and imports the chosen ones', async () => {
    const sent = stubDaemon({ status: 200, body: { contacts: CONTACTS } });
    const dialog = open();
    expect(disabled(within(dialog).getByRole('button', { name: 'Cerca' }))).toBe(true);
    search(dialog, '  rubrica ');
    await within(dialog).findByText('Rubrica Uno');
    expect(sent[0]?.path).toBe('/api/crm/address-book?q=rubrica');
    expect(await within(dialog).findByText('Nel CRM')).toBeTruthy();
    expect(within(dialog).getByText('Senza email')).toBeTruthy();

    const start = within(dialog).getByRole('button', { name: /^Importa/ });
    expect(disabled(start)).toBe(true);
    fireEvent.click(within(dialog).getByRole('checkbox', { name: 'Scegli tutti' }));
    fireEvent.click(within(dialog).getByRole('checkbox', { name: 'Rubrica Tre' }));
    expect(start.textContent).toBe('Importa 2 contatti');
    fireEvent.click(start);

    expect(await screen.findByText('Aggiornati: 1')).toBeTruthy();
    expect(screen.getByText('Aggiunti: 0')).toBeTruthy();
    // A failure is named by its contact, and there is no file to download.
    expect(screen.getByText('Rubrica Senza Email: Il nome è troppo lungo.')).toBeTruthy();
    expect(screen.queryByRole('button', { name: /Scarica/ })).toBeNull();
    expect(sent.slice(1)).toEqual([
      {
        path: '/api/crm/people/upsert',
        body: {
          match: 'rubrica.uno@aura.test',
          name: 'Rubrica Uno',
          custom_fields: { emails: ['rubrica.uno@aura.test'], job_title: 'Buyer' },
        },
      },
      { path: '/api/crm/people', body: { name: 'Rubrica Senza Email' } },
    ]);
  });

  it('says when the address book is not there', async () => {
    stubDaemon({ status: 503, body: { error: 'address_book_unavailable' } });
    const dialog = open();
    search(dialog, 'rubrica');
    expect((await within(dialog).findByRole('alert')).textContent).toMatch(
      /^La rubrica non è disponibile/,
    );
  });

  it('says that the company is not searched when nothing matches', async () => {
    stubDaemon({ status: 200, body: { contacts: [] } });
    const dialog = open();
    search(dialog, 'Alfa Meccanica');
    expect(await within(dialog).findByText(/Nessun contatto ha "Alfa Meccanica"/)).toBeTruthy();
  });
});
