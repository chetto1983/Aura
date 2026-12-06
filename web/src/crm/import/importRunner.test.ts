import { afterEach, describe, expect, it, vi } from 'vitest';
import type { ImportRow } from './csvImport';
import { runImport, type ImportProgress } from './importRunner';

function row(
  line: number,
  match: string,
  problems: ImportRow['problems'] = [],
  company = '',
): ImportRow {
  return {
    line,
    cells: [],
    name: `P${String(line)}`,
    match,
    company,
    write: { name: `P${String(line)}` },
    problems,
  };
}

interface Answer {
  readonly status: number;
  readonly body?: unknown;
  readonly retryAfter?: string;
}

/** Answers each request in turn, as the daemon's routes do, and records what was sent. */
function stubRoutes(...answers: Answer[]) {
  const sent: { url: string; body: unknown }[] = [];
  vi.stubGlobal(
    'fetch',
    vi.fn((input: RequestInfo | URL, init?: RequestInit) => {
      sent.push({
        url: typeof input === 'string' ? input : input instanceof URL ? input.href : input.url,
        body: JSON.parse(typeof init?.body === 'string' ? init.body : 'null') as unknown,
      });
      const answer = answers[sent.length - 1] ?? { status: 500 };
      const headers: Record<string, string> =
        answer.retryAfter === undefined ? {} : { 'Retry-After': answer.retryAfter };
      return Promise.resolve(
        new Response(JSON.stringify(answer.body ?? { data: { id: 'x' } }), {
          status: answer.status,
          headers,
        }),
      );
    }),
  );
  return sent;
}

const EMPTY: Answer = {
  status: 200,
  body: { items: [], page: 1, per_page: 25, total: 0, has_more: false },
};

function named(name: string) {
  return { id: `id-${name}`, attributes: { name, custom_fields: {} } };
}

/** A list answering one record named `name`, among one that only contains it. */
function namesake(name: string): Answer {
  return {
    status: 200,
    body: {
      items: [named(`${name} bis`), named(name)],
      page: 1,
      per_page: 25,
      total: 2,
      has_more: false,
    },
  };
}

afterEach(() => {
  vi.unstubAllGlobals();
});

describe('an import', () => {
  it('upserts a row with its match, creates one without, skips one with problems', async () => {
    const sent = stubRoutes({ status: 201 }, { status: 200 }, EMPTY, { status: 200 });
    const progress: ImportProgress[] = [];
    const result = await runImport(
      'people',
      [row(2, 'a@b.it'), row(3, 'c@d.it'), row(4, ''), row(5, 'e@f.it', [{ kind: 'name' }])],
      { signal: new AbortController().signal, onProgress: (p) => progress.push(p) },
    );
    expect(result.cancelled).toBe(false);
    expect(result.outcomes).toEqual([
      { line: 2, status: 'created' },
      { line: 3, status: 'updated' },
      { line: 4, status: 'created' },
      { line: 5, status: 'failed', code: 'problems', message: '' },
    ]);
    expect(sent.map((s) => s.url.split('?')[0])).toEqual([
      '/api/crm/people/upsert',
      '/api/crm/people/upsert',
      '/api/crm/people',
      '/api/crm/people',
    ]);
    expect(sent[0]?.body).toEqual({ match: 'a@b.it', name: 'P2' });
    expect(progress.at(-1)).toEqual({ done: 4, total: 4, waiting: 0 });
  });

  it('stops a row without its match when a record already holds its name', async () => {
    const sent = stubRoutes(namesake('p4'), namesake('P4 '));
    const result = await runImport('people', [row(4, ''), { ...row(5, ''), name: 'p4' }], {
      signal: new AbortController().signal,
      onProgress: () => undefined,
    });
    expect(result.outcomes).toEqual([
      { line: 4, status: 'failed', code: 'crm_name_exists', message: 'P4' },
      { line: 5, status: 'failed', code: 'crm_name_exists', message: 'p4' },
    ]);
    expect(sent.map((s) => s.url)).toEqual([
      `/api/crm/people?filter=${encodeURIComponent('{"name":{"$contains":"P4"}}')}`,
      `/api/crm/people?filter=${encodeURIComponent('{"name":{"$contains":"p4"}}')}`,
    ]);
  });

  it('a stop pressed during a name lookup ends the lookup, as fetch aborts it', async () => {
    const stop = new AbortController();
    vi.stubGlobal(
      'fetch',
      vi.fn(
        (_input: RequestInfo | URL, init?: RequestInit) =>
          // A CRM that never answers: only the abort ends the request.
          new Promise((_resolve, reject) => {
            init?.signal?.addEventListener('abort', () => {
              reject(new DOMException('aborted', 'AbortError'));
            });
          }),
      ),
    );
    const running = runImport('people', [row(4, ''), row(5, '')], {
      signal: stop.signal,
      onProgress: () => undefined,
    });
    stop.abort();
    const result = await running;
    expect(result.cancelled).toBe(true);
    expect(result.outcomes).toEqual([
      { line: 4, status: 'failed', code: 'cancelled', message: '' },
    ]);
  });

  it('stops a row without its match when the names containing it run past a page', async () => {
    const sent = stubRoutes({
      status: 200,
      body: { items: [named('P44')], page: 1, per_page: 25, total: 30, has_more: true },
    });
    const result = await runImport('companies', [row(4, '')], {
      signal: new AbortController().signal,
      onProgress: () => undefined,
    });
    expect(result.outcomes).toEqual([
      { line: 4, status: 'failed', code: 'crm_name_unsure', message: 'P4' },
    ]);
    expect(sent).toHaveLength(1);
  });

  it('keeps Relaticle’s reason for a refused row and goes on', async () => {
    stubRoutes(
      { status: 422, body: { error: 'crm_refused', message: 'Il campo nome è obbligatorio.' } },
      {
        status: 409,
        body: { error: 'crm_duplicates', message: 'More than one record', matches: ['a', 'b'] },
      },
      { status: 201 },
    );
    const result = await runImport(
      'people',
      [row(2, 'a@b.it'), row(3, 'c@d.it'), row(4, 'e@f.it')],
      {
        signal: new AbortController().signal,
        onProgress: () => undefined,
      },
    );
    expect(result.outcomes).toEqual([
      { line: 2, status: 'failed', code: 'crm_refused', message: 'Il campo nome è obbligatorio.' },
      { line: 3, status: 'failed', code: 'crm_duplicates', message: 'More than one record' },
      { line: 4, status: 'created' },
    ]);
  });

  it('waits as long as a busy CRM asks, then sends the same row again', async () => {
    const sent = stubRoutes({ status: 429, retryAfter: '7' }, { status: 201 });
    const waits: number[] = [];
    const progress: ImportProgress[] = [];
    const result = await runImport('people', [row(2, 'a@b.it')], {
      signal: new AbortController().signal,
      onProgress: (p) => progress.push(p),
      wait: (ms) => {
        waits.push(ms);
        return Promise.resolve();
      },
    });
    expect(waits).toEqual([7000]);
    expect(progress.some((p) => p.waiting === 7)).toBe(true);
    expect(sent).toHaveLength(2);
    expect(result.outcomes).toEqual([{ line: 2, status: 'created' }]);
  });

  it('gives up on a row the CRM keeps busy', async () => {
    stubRoutes(...Array.from({ length: 6 }, () => ({ status: 429 })));
    const result = await runImport('people', [row(2, 'a@b.it')], {
      signal: new AbortController().signal,
      onProgress: () => undefined,
      wait: () => Promise.resolve(),
    });
    expect(result.outcomes).toEqual([{ line: 2, status: 'failed', code: 'crm_busy', message: '' }]);
  });

  it('stops before the next row when cancelled, keeping what was written', async () => {
    const controller = new AbortController();
    const sent = stubRoutes({ status: 201 }, { status: 201 });
    const result = await runImport('people', [row(2, 'a@b.it'), row(3, 'c@d.it')], {
      signal: controller.signal,
      onProgress: (p) => {
        if (p.done === 1) controller.abort();
      },
    });
    expect(result).toEqual({
      outcomes: [{ line: 2, status: 'created' }],
      cancelled: true,
      companiesCreated: 0,
    });
    expect(sent).toHaveLength(1);
  });

  it('stops a busy wait when cancelled, and counts that row as stopped', async () => {
    vi.useFakeTimers();
    const controller = new AbortController();
    stubRoutes({ status: 429, retryAfter: '30' });
    const run = runImport('people', [row(2, 'a@b.it')], {
      signal: controller.signal,
      onProgress: (p) => {
        if (p.waiting === 30) controller.abort();
      },
    });
    await vi.runAllTimersAsync();
    expect((await run).outcomes).toEqual([
      { line: 2, status: 'failed', code: 'cancelled', message: '' },
    ]);
    vi.useRealTimers();
  });

  it('counts a row whose create or call failed, with what it knows', async () => {
    stubRoutes({ status: 422, body: { error: 'crm_refused', message: 'Nome troppo lungo.' } });
    const refused = await runImport('people', [row(2, '')], {
      signal: new AbortController().signal,
      onProgress: () => undefined,
    });
    expect(refused.outcomes).toEqual([
      { line: 2, status: 'failed', code: 'crm_refused', message: 'Nome troppo lungo.' },
    ]);
    vi.stubGlobal(
      'fetch',
      vi.fn(() => Promise.reject(new TypeError('Failed to fetch'))),
    );
    const offline = await runImport('people', [row(3, 'a@b.it')], {
      signal: new AbortController().signal,
      onProgress: () => undefined,
    });
    expect(offline.outcomes).toEqual([
      { line: 3, status: 'failed', code: '', message: 'TypeError: Failed to fetch' },
    ]);
  });
});
