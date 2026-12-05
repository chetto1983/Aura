import { crmBase, createCRMRecord, type CRMEntity } from '../crmApi';
import type { ImportRow } from './csvImport';
import { HttpError, httpErrorFrom, jsonRequest } from '@/api/json';

/**
 * Sends an import's rows one at a time: a row with its match value through the upsert, a row
 * without one as a new record. Relaticle allows 60 REST writes a minute on its free plan (spec
 * §8), so a busy answer waits for its Retry-After and the row is sent again. A row with problems
 * is not sent. Cancelling stops before the next row; what was written stays.
 */

export type RowOutcome =
  | { readonly line: number; readonly status: 'created' | 'updated' }
  | {
      readonly line: number;
      readonly status: 'failed';
      /** The route's code (crm_refused, crm_duplicates, ...), or `problems` for a row not sent. */
      readonly code: string;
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

/** A busy row is tried again this many times before it counts as failed. */
const BUSY_RETRIES = 5;

function sleep(ms: number, signal: AbortSignal): Promise<void> {
  return new Promise((resolve) => {
    const timer = setTimeout(resolve, ms);
    signal.addEventListener(
      'abort',
      () => {
        clearTimeout(timer);
        resolve();
      },
      { once: true },
    );
  });
}

function failed(line: number, error: unknown, signal?: AbortSignal): RowOutcome {
  if (signal?.aborted === true) return { line, status: 'failed', code: 'cancelled', message: '' };
  if (error instanceof HttpError) {
    return { line, status: 'failed', code: error.reason, message: error.detail };
  }
  return { line, status: 'failed', code: '', message: String(error) };
}

/** The CRM asked to wait this many seconds before the row is sent again. */
interface Busy {
  readonly busy: number;
}

async function upsert(
  entity: CRMEntity,
  row: ImportRow,
  signal: AbortSignal,
): Promise<RowOutcome | Busy> {
  const res = await jsonRequest(
    'POST',
    `${crmBase}/${entity}/upsert`,
    { match: row.match, ...row.write },
    signal,
  );
  if (res.status === 429) {
    const seconds = Number(res.headers.get('Retry-After'));
    return { busy: Number.isFinite(seconds) && seconds > 0 ? Math.min(seconds, 60) : 1 };
  }
  if (!res.ok) return failed(row.line, await httpErrorFrom(res));
  return { line: row.line, status: res.status === 201 ? 'created' : 'updated' };
}

async function sendRow(
  entity: CRMEntity,
  row: ImportRow,
  options: RunOptions,
  progress: (waiting: number) => void,
): Promise<RowOutcome> {
  if (row.match === '') {
    try {
      await createCRMRecord(entity, row.write);
      return { line: row.line, status: 'created' };
    } catch (error) {
      return failed(row.line, error);
    }
  }
  const wait = options.wait ?? sleep;
  for (let attempt = 0; attempt <= BUSY_RETRIES; attempt += 1) {
    try {
      const outcome = await upsert(entity, row, options.signal);
      if (!('busy' in outcome)) return outcome;
      progress(outcome.busy);
      await wait(outcome.busy * 1000, options.signal);
      progress(0);
      if (options.signal.aborted)
        return { line: row.line, status: 'failed', code: 'cancelled', message: '' };
    } catch (error) {
      return failed(row.line, error, options.signal);
    }
  }
  return { line: row.line, status: 'failed', code: 'crm_busy', message: '' };
}

export interface ImportResult {
  readonly outcomes: readonly RowOutcome[];
  readonly cancelled: boolean;
}

export async function runImport(
  entity: CRMEntity,
  rows: readonly ImportRow[],
  options: RunOptions,
): Promise<ImportResult> {
  const outcomes: RowOutcome[] = [];
  for (const row of rows) {
    const progress = (waiting: number) => {
      options.onProgress({ done: outcomes.length, total: rows.length, waiting });
    };
    progress(0);
    // After the progress: a stop pressed on it must not send this row.
    if (options.signal.aborted) return { outcomes, cancelled: true };
    outcomes.push(
      row.problems.length > 0
        ? { line: row.line, status: 'failed', code: 'problems', message: '' }
        : await sendRow(entity, row, options, progress),
    );
  }
  options.onProgress({ done: outcomes.length, total: rows.length, waiting: 0 });
  return { outcomes, cancelled: false };
}
