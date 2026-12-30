import { describe, expect, it } from 'vitest';
import {
  documentHref,
  listKey,
  readDocumentQuery,
  resultHref,
  savedViewHref,
  toCheckHref,
  writeDocumentQuery,
} from './documentRoute';

describe('document result routes', () => {
  it('keeps the document-only default and permits media only through an explicit category', () => {
    for (const search of ['', 'file_type=', 'file_type=unsupported']) {
      expect(readDocumentQuery(search).filter.fileType).toBe('documents');
    }
    for (const category of ['all', 'audio', 'video', 'image', 'code']) {
      expect(readDocumentQuery(`file_type=${category}`).filter.fileType).toBe(category);
    }
  });
  it('round trips filters, paging and display through direct detail links', () => {
    const search =
      '?q=Cedar&file_type=video&inbox=true&type=t1&type=t2&offset=50&limit=50&sort=-indexed_at&display=cards';
    const state = readDocumentQuery(search);
    const link = documentHref('a/b', '/documents/inbox', state);
    expect(link.startsWith('/documents/document/a%2Fb?')).toBe(true);
    const params = new URLSearchParams(link.split('?')[1]);
    expect(resultHref(params)).toBe(`/documents/inbox?${writeDocumentQuery(state)}`);
    expect(readDocumentQuery(params.toString())).toEqual(state);
  });
  it('opens an address that names a search mode as any other', () => {
    for (const mode of ['name', 'content', 'other']) {
      expect(readDocumentQuery(`q=Cedar&search_mode=${mode}`)).toEqual(
        readDocumentQuery('q=Cedar'),
      );
    }
  });
  it('reads the old list as the table, and takes the browser view when none is named', () => {
    expect(readDocumentQuery('display=compact').display).toBe('table');
    expect(readDocumentQuery('').display).toBe('cards');
    localStorage.setItem('aura.documents.display', '"table"');
    expect(readDocumentQuery('').display).toBe('table');
    expect(readDocumentQuery('display=cards').display).toBe('cards');
    const view = { id: 'v', name: 'n', version: 1, pinned: false, dashboard: false } as const;
    expect(savedViewHref({ ...view, query: 'q=x', display: 'compact' })).toContain('display=table');
    localStorage.clear();
  });
  it('opens a page of 50, in an order the list offers, with no filter the page cannot show', () => {
    const state = readDocumentQuery(
      'needs_review=true&duplicates=true&include_unreviewed=false&limit=100&sort=indexed_at',
    );
    expect(state).toEqual(readDocumentQuery(''));
    expect(state.page).toEqual({ sort: '-indexed_at', offset: 0, limit: 50 });
    expect(writeDocumentQuery(state)).not.toMatch(/needs_review|duplicates|include_unreviewed/);
    expect(readDocumentQuery('sort=-file_name').page.sort).toBe('-file_name');
    expect(readDocumentQuery('sort=size_bytes').page.sort).toBe('-indexed_at');
  });
  it('knows two addresses of one list, whatever the page and the view', () => {
    const list = 'type=t1&file_type=documents&sort=-indexed_at';
    expect(listKey(`${list}&offset=50&display=table&from=%2Fdocuments%2Flibrary`)).toBe(
      listKey(`${list}&display=cards`),
    );
    expect(listKey(list)).not.toBe(listKey(`${list}&type=t2`));
    expect(listKey(list)).not.toBe(listKey('type=t1&file_type=documents&sort=file_name'));
  });
  it('walks the papers to check from the first, and leads back to them', () => {
    const [path, search = ''] = toCheckHref('d1', 'table').split('?');
    expect(path).toBe('/documents/document/d1');
    const { filter, page, display } = readDocumentQuery(search);
    expect(filter.inbox).toBe(true);
    expect([page.sort, page.offset, display]).toEqual(['-indexed_at', 0, 'table']);
    expect(resultHref(new URLSearchParams(search))).toMatch(/^\/documents\/inbox\?/);
  });
  it('rejects external return destinations', () => {
    expect(resultHref(new URLSearchParams('from=https://evil.test'))).toMatch(
      /^\/documents\/library\?/,
    );
    expect(readDocumentQuery('limit=-1&offset=NaN&display=bad').page).toEqual({
      sort: '-indexed_at',
      offset: 0,
      limit: 50,
    });
  });
});
