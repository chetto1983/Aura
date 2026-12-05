import { crmBase, fetchCRMList, type CRMFilter, type CRMShow } from '../crmApi';
import { ImportStop, post, type SendOptions } from './importSend';

/**
 * A people file's company column, turned into the company the person is linked to. A cell that
 * reads as a web address is matched on the company's domains, anything else on its name, letter
 * case aside; a company not found is created, so a second import finds it. Relaticle's own import
 * creates a company for every name, since names are not unique; here a name held by several
 * companies stops the row instead of guessing between them (spec §8).
 */

/** `acme.it`, `www.acme.it`, `https://acme.it/chi-siamo`: an address, not a name. */
const ADDRESS = /^(https?:\/\/)?([a-z0-9-]+\.)+[a-z]{2,}(\/\S*)?$/i;

export function companyHost(cell: string): string {
  if (!ADDRESS.test(cell)) return '';
  return cell
    .replace(/^https?:\/\//i, '')
    .replace(/^www\./i, '')
    .replace(/\/.*$/, '')
    .toLowerCase();
}

/** A name as a person types it: spaces collapsed. */
function spaced(text: string): string {
  return text.trim().replace(/\s+/g, ' ');
}

function sameName(a: string, b: string): boolean {
  return spaced(a).toLocaleLowerCase('it') === spaced(b).toLocaleLowerCase('it');
}

async function findCompanies(cell: string, host: string, signal: AbortSignal): Promise<string[]> {
  // $eq on a name minds letter case and $contains does not (measured 2026-12-05): the page of
  // names containing the cell is narrowed to the equal ones here.
  const filter: CRMFilter =
    host === ''
      ? { name: { $contains: spaced(cell) } }
      : { custom_fields: { domains: { $has_any: [host] } } };
  signal.throwIfAborted();
  const page = await fetchCRMList('companies', { filter, include: [] });
  const found = page.items
    .filter((item) => host !== '' || sameName(item.attributes.name, cell))
    .map((item) => item.id);
  // Past the first page there may be an equal name, or a second one: creating one more, or linking
  // the one found, would be a guess. Two already found are ambiguous whatever the next page holds.
  if (found.length < 2 && page.has_more) throw new ImportStop('crm_company_unsure', cell);
  return found;
}

async function createCompany(cell: string, host: string, options: SendOptions): Promise<string> {
  const body =
    host === '' ? { name: spaced(cell) } : { name: host, custom_fields: { domains: [host] } };
  const res = await post(`${crmBase}/companies`, body, options);
  return ((await res.json()) as CRMShow).data.id;
}

export interface CompanyLinks {
  /** The company's id, found or created; it throws when the row cannot be linked. */
  readonly link: (cell: string, options: SendOptions) => Promise<string>;
  /** Companies this import created. */
  readonly created: () => number;
}

/** Resolves each company once per import: every row naming it waits on the same answer. */
export function companyLinks(): CompanyLinks {
  const known = new Map<string, Promise<string>>();
  let created = 0;
  async function resolve(cell: string, host: string, options: SendOptions): Promise<string> {
    const found = await findCompanies(cell, host, options.signal);
    if (found.length > 1) throw new ImportStop('crm_company_ambiguous', cell);
    const [id] = found;
    if (id !== undefined) return id;
    const createdId = await createCompany(cell, host, options);
    created += 1;
    return createdId;
  }
  return {
    link: (cell, options) => {
      const host = companyHost(cell);
      const key = host === '' ? `name:${spaced(cell).toLocaleLowerCase('it')}` : `host:${host}`;
      let answer = known.get(key);
      if (answer === undefined) {
        answer = resolve(cell, host, options);
        known.set(key, answer);
      }
      return answer;
    },
    created: () => created,
  };
}
