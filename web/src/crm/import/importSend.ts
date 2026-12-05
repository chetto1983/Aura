import { httpErrorFrom, jsonRequest } from '@/api/json';

/**
 * One write of an import. Relaticle allows 60 REST writes a minute on its free plan (spec §8), so
 * a busy answer waits for its Retry-After and the write is sent again, a row and a company it
 * creates alike.
 */

/** A row stopped for a reason of the import's own: it was stopped, the CRM stayed busy, or its
 * company's name is held by several companies. `value` is what the reason names. */
export class ImportStop extends Error {
  readonly code: string;
  readonly value: string;

  constructor(code: string, value = '') {
    super(code);
    this.name = 'ImportStop';
    this.code = code;
    this.value = value;
  }
}

export interface SendOptions {
  readonly signal: AbortSignal;
  readonly wait: (ms: number, signal: AbortSignal) => Promise<void>;
  /** Seconds the CRM asked to wait, then 0 once the wait is over. */
  readonly onWait: (seconds: number) => void;
}

/** A busy write is tried again this many times before the row counts as failed. */
const BUSY_RETRIES = 5;

export function sleep(ms: number, signal: AbortSignal): Promise<void> {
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

/** POSTs body, waiting out a busy CRM; a refusal throws the route's HttpError. */
export async function post(url: string, body: unknown, options: SendOptions): Promise<Response> {
  for (let attempt = 0; attempt <= BUSY_RETRIES; attempt += 1) {
    const res = await jsonRequest('POST', url, body, options.signal);
    if (res.status !== 429) {
      if (!res.ok) throw await httpErrorFrom(res);
      return res;
    }
    const seconds = Number(res.headers.get('Retry-After'));
    const busy = Number.isFinite(seconds) && seconds > 0 ? Math.min(seconds, 60) : 1;
    options.onWait(busy);
    await options.wait(busy * 1000, options.signal);
    options.onWait(0);
    if (options.signal.aborted) throw new ImportStop('cancelled');
  }
  throw new ImportStop('crm_busy');
}
