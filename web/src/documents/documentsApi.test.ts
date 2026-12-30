import { describe, expect, it, vi } from 'vitest';
import {
  errorMessage,
  bulkApply,
  CountChangedError,
  documentsQuery,
  EMPTY_FILTER,
  sourceOf,
  withField,
  type DocumentsFilter,
} from './documentsApi';
import { HttpError } from '@/api/json';
import i18n from '@/i18n/i18n';

describe('errorMessage', () => {
  it('says a failed write in the page’s own words, never in the server’s', async () => {
    await i18n.changeLanguage('it');
    const answered = (status: number, code: string) =>
      new HttpError(status, code, 'invalid document field: label 4f1c already exists');

    expect(errorMessage(answered(404, 'not_found'))).toBe(
      'Quello che stavi usando non c’è più. Ricarica la pagina.',
    );
    expect(errorMessage(answered(400, 'name_taken'))).toBe('C’è già una voce con questo nome.');
    expect(errorMessage(answered(400, 'invalid'))).toBe('Controlla quello che hai scritto.');
    expect(errorMessage(answered(500, 'internal'))).toBe('Riprova.');
    expect(errorMessage(new TypeError('Failed to fetch'))).toBe('Riprova.');
  });
});

describe('documentsQuery', () => {
  it('explicitly requests Documents for the default library', () => {
    expect(documentsQuery(EMPTY_FILTER, { sort: '', offset: 0, limit: 50 })).toBe(
      'file_type=documents&offset=0&limit=50',
    );
  });

  it('spells every filter the way the API reads it', () => {
    const filter: DocumentsFilter = {
      ...EMPTY_FILTER,
      include: { type: ['t1', 't2'], counterparty: [], tags: ['g1'] },
      exclude: { type: [], counterparty: ['c9'], tags: [] },
      unassigned: ['tags'],
      tagsMode: 'all',
      dateFrom: '2026-01-01',
      dateTo: '2026-03-31',
      search: ' fattura ',
    };
    const params = new URLSearchParams(
      documentsQuery(filter, { sort: '-indexed_at', offset: 50, limit: 50 }),
    );
    expect(params.getAll('type')).toEqual(['t1', 't2']);
    expect(params.getAll('tags')).toEqual(['g1']);
    expect(params.getAll('counterparty_not')).toEqual(['c9']);
    expect(params.getAll('unassigned')).toEqual(['tags']);
    expect(params.get('tags_mode')).toBe('all');
    expect(params.get('date_from')).toBe('2026-01-01');
    expect(params.get('date_to')).toBe('2026-03-31');
    expect(params.get('q')).toBe('fattura');
    expect(params.get('sort')).toBe('-indexed_at');
    expect(params.get('offset')).toBe('50');
  });
});

describe('withField', () => {
  it('adds a value to a field, takes it out of the opposite list, and toggles it off', () => {
    const excluded: DocumentsFilter = {
      ...EMPTY_FILTER,
      exclude: { ...EMPTY_FILTER.exclude, type: ['t1'] },
    };
    const included = withField(excluded, 'include', 'type', 't1');
    expect(included.include.type).toEqual(['t1']);
    expect(included.exclude.type).toEqual([]);
    expect(withField(included, 'include', 'type', 't1').include.type).toEqual([]);
  });
});

describe('sourceOf', () => {
  it('names who set a value, and nothing for the operator', () => {
    expect(sourceOf('operator')).toBeNull();
    expect(sourceOf('rule:l-1')).toBe('rule');
    expect(sourceOf('copied')).toBe('copied');
    expect(['extractor', 'classifier', 'llm'].map(sourceOf)).toEqual(['aura', 'aura', 'aura']);
    expect(sourceOf('someone')).toBeNull();
  });
});

describe('bulkApply', () => {
  it('sends a filter selection with the count the operator confirmed, and reads a changed count', async () => {
    const sent: unknown[] = [];
    vi.stubGlobal(
      'fetch',
      vi.fn((_input: RequestInfo | URL, init?: RequestInit) => {
        sent.push(typeof init?.body === 'string' ? (JSON.parse(init.body) as unknown) : undefined);
        return Promise.resolve(
          new Response(JSON.stringify({ error: 'count_changed', count: 25 }), { status: 409 }),
        );
      }),
    );
    const filter: DocumentsFilter = {
      ...EMPTY_FILTER,
      include: { ...EMPTY_FILTER.include, type: ['t1'] },
      search: 'nota',
    };
    const diff = { set: [{ field: 'tag', value_key: 'g1' }], remove: [] };
    await expect(
      bulkApply({ kind: 'filter', filter, exclude: ['d9'], expectedCount: 24 }, diff),
    ).rejects.toEqual(new CountChangedError(25));
    expect(sent[0]).toEqual({
      selection: {
        filter: {
          type: ['t1'],
          counterparty: [],
          tags: [],
          type_not: [],
          counterparty_not: [],
          tags_not: [],
          unassigned: [],
          tags_mode: 'any',
          date_from: '',
          date_to: '',
          q: 'nota',
          file_type: 'documents',
          inbox: false,
          custom: [],
        },
        exclude: ['d9'],
        expected_count: 24,
      },
      diff,
    });
    vi.unstubAllGlobals();
  });
});

it('keeps an equal-sized media selection on the same GET and bulk filter', async () => {
  let sent: unknown;
  vi.stubGlobal(
    'fetch',
    vi.fn((_url: unknown, init?: RequestInit) => {
      sent = JSON.parse(typeof init?.body === 'string' ? init.body : '{}');
      return Promise.resolve(new Response(JSON.stringify({ applied: 2 })));
    }),
  );
  const filter = {
    ...EMPTY_FILTER,
    fileType: 'video' as const,
    inbox: true,
    custom: [{ field: 'custom:invoice', operator: 'eq' as const, value: 'Cedar' }],
  };
  const query = new URLSearchParams(documentsQuery(filter, { sort: '', offset: 0, limit: 50 }));
  await bulkApply(
    { kind: 'filter', filter, exclude: [], expectedCount: 2 },
    { set: [{ field: 'tag', value_key: 'g1' }], remove: [] },
  );
  expect(query.get('file_type')).toBe('video');
  expect(query.get('inbox')).toBe('true');
  expect(JSON.parse(query.get('custom') ?? 'null')).toEqual(filter.custom);
  expect(sent).toMatchObject({
    selection: {
      expected_count: 2,
      filter: { file_type: 'video', inbox: true, custom: filter.custom },
    },
  });
  vi.unstubAllGlobals();
});
