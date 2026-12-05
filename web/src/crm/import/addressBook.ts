import { crmBase, fetchAllRecords, type CRMFieldValue, type CRMSchema } from '../crmApi';
import { COMPANY_TARGET, NAME_TARGET, type Mapping, type ParsedCSV } from './csvImport';
import { getJSON } from '@/api/json';

/**
 * The person's own address book (Gofer's contacts, through GET /api/crm/address-book), turned
 * into the same file an import reads: one column per field the CRM takes, so a contact goes
 * through the same checks, the same upsert on its email and the same company link as a CSV row.
 */

export interface AddressContact {
  readonly id: string;
  readonly name: string;
  readonly emails: readonly string[];
  readonly phones: readonly string[];
  readonly organization: string;
  readonly title: string;
}

/** Gofer matches a name or an address as written, not the company (measured 2026-12-05). */
export async function searchAddressBook(query: string): Promise<AddressContact[]> {
  const answer = await getJSON<{ contacts: AddressContact[] }>(
    `${crmBase}/address-book?q=${encodeURIComponent(query.trim())}`,
  );
  return answer.contacts;
}

/** A contact's columns, each with the target it maps to. */
const COLUMNS: readonly {
  readonly header: string;
  readonly target: string;
  readonly cell: (contact: AddressContact) => string;
}[] = [
  { header: 'Nome', target: NAME_TARGET, cell: (c) => c.name },
  { header: 'E-mail', target: 'emails', cell: (c) => c.emails.join(';') },
  { header: 'Telefono', target: 'phone_number', cell: (c) => c.phones.join(';') },
  { header: 'Qualifica', target: 'job_title', cell: (c) => c.title },
  { header: 'Azienda', target: COMPANY_TARGET, cell: (c) => c.organization },
];

/** The chosen contacts as an import's file and mapping. A field the CRM lacks is left unmapped. */
export function contactsFile(
  contacts: readonly AddressContact[],
  schema: CRMSchema | undefined,
): { readonly csv: ParsedCSV; readonly mapping: Mapping } {
  const fields = schema?.custom_fields ?? {};
  return {
    csv: {
      headers: COLUMNS.map((column) => column.header),
      rows: contacts.map((contact) => COLUMNS.map((column) => column.cell(contact))),
      dropped: 0,
    },
    mapping: COLUMNS.map(({ target }) =>
      target === NAME_TARGET || target === COMPANY_TARGET || target in fields ? target : '',
    ),
  };
}

function emailsOf(value: CRMFieldValue | undefined): string[] {
  if (!Array.isArray(value)) return [];
  return (value as readonly unknown[]).map((entry) =>
    typeof entry === 'string'
      ? entry.toLowerCase()
      : typeof entry === 'object' && entry !== null && 'label' in entry
        ? String(entry.label).toLowerCase()
        : '',
  );
}

/** The contacts' emails already on a person in the CRM, lower-cased: the ones an import updates. */
export async function emailsInCRM(contacts: readonly AddressContact[]): Promise<Set<string>> {
  const asked = [...new Set(contacts.flatMap((c) => c.emails.map((e) => e.toLowerCase())))];
  if (asked.length === 0) return new Set();
  // Up to 50 contacts, each with its emails: more people than one page of 25 can match.
  const { items } = await fetchAllRecords('people', {
    filter: { custom_fields: { emails: { $has_any: asked } } },
    include: [],
  });
  return new Set(items.flatMap((item) => emailsOf(item.attributes.custom_fields.emails)));
}
