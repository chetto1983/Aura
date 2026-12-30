import { describe, expect, it } from 'vitest';
import { readDocumentQuery, writeDocumentQuery, documentHref, resultHref } from './documentRoute';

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
      '?q=Cedar&file_type=video&inbox=true&type=t1&type=t2&offset=50&limit=25&sort=-indexed_at&display=cards';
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
