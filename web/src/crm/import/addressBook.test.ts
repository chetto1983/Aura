import { afterEach, describe, expect, it, vi } from 'vitest';
import type { CRMSchema } from '../crmApi';
import { contactsFile, emailsInCRM, type AddressContact } from './addressBook';
import { importRows } from './csvImport';

const SCHEMA: CRMSchema = {
  custom_fields: {
    emails: { name: 'Email', type: 'email' },
    phone_number: { name: 'Telefono', type: 'phone' },
    job_title: { name: 'Qualifica', type: 'text' },
  },
};

const UNO: AddressContact = {
  id: 'c1',
  name: 'Rubrica Uno',
  emails: ['Rubrica.Uno@aura.test', 'uno.casa@aura.test'],
  phones: ['+39 011 555 0101'],
  organization: 'Alfa Meccanica',
  title: 'Buyer',
};
const SENZA: AddressContact = {
  id: 'c2',
  name: 'Rubrica Senza Email',
  emails: [],
  phones: [],
  organization: '',
  title: '',
};

afterEach(() => {
  vi.unstubAllGlobals();
});

describe('contacts as an import', () => {
  it('becomes the rows a file would: matched on the first email, linked to the company', () => {
    const { csv, mapping } = contactsFile([UNO, SENZA], SCHEMA);
    const [uno, senza] = importRows(csv, mapping, 'people', SCHEMA);
    expect(uno).toMatchObject({
      name: 'Rubrica Uno',
      match: 'Rubrica.Uno@aura.test',
      company: 'Alfa Meccanica',
      problems: [],
      write: {
        name: 'Rubrica Uno',
        custom_fields: {
          emails: ['Rubrica.Uno@aura.test', 'uno.casa@aura.test'],
          phone_number: ['+39 011 555 0101'],
          job_title: 'Buyer',
        },
      },
    });
    // No email: nothing to match on, so it is created; nothing empty is sent.
    expect(senza).toMatchObject({ match: '', company: '', write: { name: 'Rubrica Senza Email' } });
  });

  it('leaves out a field the CRM does not have', () => {
    const schema: CRMSchema = { custom_fields: { emails: { name: 'Email', type: 'email' } } };
    const { csv, mapping } = contactsFile([UNO], schema);
    expect(mapping).toEqual(['name', 'emails', '', '', 'company']);
    expect(importRows(csv, mapping, 'people', schema)[0]?.write).toEqual({
      name: 'Rubrica Uno',
      custom_fields: { emails: ['Rubrica.Uno@aura.test', 'uno.casa@aura.test'] },
    });
  });
});

describe('contacts already in the CRM', () => {
  it('asks once for every email, in lower case, and reads every page', async () => {
    const urls: URL[] = [];
    vi.stubGlobal(
      'fetch',
      vi.fn((input: RequestInfo | URL) => {
        const url = new URL(
          typeof input === 'string' ? input : input instanceof URL ? input.href : input.url,
          'http://cockpit',
        );
        urls.push(url);
        const page = Number(url.searchParams.get('page') ?? '1');
        const emails = page === 1 ? [{ id: 'e1', label: 'RUBRICA.UNO@aura.test' }] : [];
        return Promise.resolve(
          new Response(
            JSON.stringify({
              items: [
                { id: `p${String(page)}`, attributes: { name: 'x', custom_fields: { emails } } },
              ],
              page,
              per_page: 25,
              total: 26,
              has_more: page === 1,
            }),
          ),
        );
      }),
    );
    const found = await emailsInCRM([UNO, SENZA]);
    expect([...found]).toEqual(['rubrica.uno@aura.test']);
    expect(urls).toHaveLength(2);
    expect(JSON.parse(urls[0]?.searchParams.get('filter') ?? '')).toEqual({
      custom_fields: { emails: { $has_any: ['rubrica.uno@aura.test', 'uno.casa@aura.test'] } },
    });
  });

  it('asks nothing for contacts without an email', async () => {
    const fetch = vi.fn();
    vi.stubGlobal('fetch', fetch);
    expect((await emailsInCRM([SENZA])).size).toBe(0);
    expect(fetch).not.toHaveBeenCalled();
  });
});
