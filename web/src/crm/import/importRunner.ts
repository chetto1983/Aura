import { crmBase, type CRMEntity } from '../crmApi';
import { companyLinks, type CompanyLinks } from './companyLinks';
import type { ImportRow } from './csvImport';
import { ImportStop, post, sleep, type SendOptions } from './importSend';
import { findNamed } from './nameLookup';
import { HttpError } from '@/api/json';

/**
 * Sends an import's rows one at a time: a row with its match value through the upsert, a row
 * without one as a new record unless a record already holds its name, a person with a company
 * linked to it first. A row with problems is not sent. Cancelling stops before the next row; what
 * was written stays.
 */

export type RowOutcome =
  | { readonly line: number; readonly status: 'created' | 'updated' }
  | {
      readonly line: number;
      readonly status: 'failed';
      /** The route's code (crm_refused, crm_duplicates, ...), `problems` for a row not sent, or
       * the import's own (cancelled, crm_busy, crm_company_ambiguous, crm_name_exists). */
      readonly code: string;
      /** The route's sentence, or what the import's own reason names. */
      readonly message: string;
    };

export interface ImportProgress {
  readonly done: number;
  readonly total: number;
  /** Seconds the CRM asked to wait, 0 while it is not. */
  readonly waiting: number;
}

export interface RunOptions {
  readonly signal: AbortSignal;
  readonly onProgress: (progress: ImportProgress) => void;
  /** Waits ms; a test replaces it. */
  readonly wait?: (ms: number, signal: AbortSignal) => Promise<void>;
}

function failed(line: number, error: unknown, signal: AbortSignal): RowOutcome {
  if (signal.aborted) return { line, status: 'failed', code: 'cancelled', message: '' };
  if (error instanceof ImportStop) {
    return { line, status: 'failed', code: error.code, message: error.value };
  }
  if (error instanceof HttpError) {
    return { line, status: 'failed', code: error.reason, message: error.detail };
  }
  return { line, status: 'failed', code: '', message: String(error) };
}

/** Without an email or a domain, a record of the same name may be the same one, and a second
 * import would add the row again: it stops with its reason, never a guess (spec §8). */
async function refuseNamesake(entity: CRMEntity, name: string, signal: AbortSignal) {
  const { ids, more } = await findNamed(entity, name, signal);
  if (ids.length > 0) throw new ImportStop('crm_name_exists', name);
  if (more) throw new ImportStop('crm_name_unsure', name);
}

async function sendRow(
  entity: CRMEntity,
  row: ImportRow,
  links: CompanyLinks,
  options: SendOptions,
): Promise<RowOutcome> {
  try {
    const upsert = row.match !== '';
    if (!upsert) await refuseNamesake(entity, row.name, options.signal);
    const write =
      row.company === ''
        ? row.write
        : { ...row.write, company_id: await links.link(row.company, options) };
    const res = await post(
      upsert ? `${crmBase}/${entity}/upsert` : `${crmBase}/${entity}`,
      upsert ? { match: row.match, ...write } : write,
      options,
    );
    return { line: row.line, status: !upsert || res.status === 201 ? 'created' : 'updated' };
  } catch (error) {
    return failed(row.line, error, options.signal);
  }
}

export interface ImportResult {
  readonly outcomes: readonly RowOutcome[];
  readonly cancelled: boolean;
  /** Companies created to link the people to. */
  readonly companiesCreated: number;
}

export async function runImport(
  entity: CRMEntity,
  rows: readonly ImportRow[],
  options: RunOptions,
): Promise<ImportResult> {
  const outcomes: RowOutcome[] = [];
  const links = companyLinks();
  const result = (cancelled: boolean) => ({
    outcomes,
    cancelled,
    companiesCreated: links.created(),
  });
  for (const row of rows) {
    const progress = (waiting: number) => {
      options.onProgress({ done: outcomes.length, total: rows.length, waiting });
    };
    progress(0);
    // After the progress: a stop pressed on it must not send this row.
    if (options.signal.aborted) return result(true);
    outcomes.push(
      row.problems.length > 0
        ? { line: row.line, status: 'failed', code: 'problems', message: '' }
        : await sendRow(entity, row, links, {
            signal: options.signal,
            wait: options.wait ?? sleep,
            onWait: progress,
          }),
    );
  }
  options.onProgress({ done: outcomes.length, total: rows.length, waiting: 0 });
  return result(false);
}
