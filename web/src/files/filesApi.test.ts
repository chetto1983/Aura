import { afterEach, describe, expect, it, vi } from 'vitest';
import {
  createFileManagerProvider,
  parseDates,
  directURL,
  FILE_MANAGER_SOURCE,
  saveBeside,
} from './filesApi';

/**
 * Captures what the provider actually put on the wire. The header is the whole subject
 * here, so nothing is asserted through a mock of our own code -- fetch is the real
 * boundary, and these are the exact arguments the browser would have received.
 */
function captureFetch(): { init: RequestInit | undefined } {
  const seen = { init: undefined as RequestInit | undefined };
  vi.stubGlobal(
    'fetch',
    vi.fn((_url: string, init?: RequestInit) => {
      seen.init = init;
      // An array satisfies both shapes the provider reads back: loadFiles hands the body
      // to parseDates, and the write handlers under test here return it untouched.
      return Promise.resolve({
        ok: true,
        json: () => Promise.resolve([]),
      } as unknown as Response);
    }),
  );
  return seen;
}

function headerOf(init: RequestInit | undefined): string | undefined {
  return (init?.headers as Record<string, string> | undefined)?.['Content-Type'];
}

afterEach(() => {
  vi.unstubAllGlobals();
});

describe('file manager provider', () => {
  /**
   * The server refuses a write whose body is not labelled application/json, which is the
   * CSRF floor: a cross-origin form can post text/plain without a preflight and cannot
   * post JSON. RestDataProvider.send overrides Rest.sendRequest and drops its
   * "application/json" default, so an unwrapped provider sends no Content-Type at all and
   * the browser stamps text/plain on the body.
   */
  it('labels a JSON body so the server will accept the write', async () => {
    const seen = captureFetch();
    const provider = createFileManagerProvider();

    await provider.send('files', 'DELETE', JSON.stringify({ ids: ['/a.txt'] }));

    expect(headerOf(seen.init)).toBe('application/json');
  });

  it('labels the writes the component itself issues', async () => {
    const seen = captureFetch();
    const provider = createFileManagerProvider();
    const handler = provider.getHandlers()['delete-files']?.handler;
    if (!handler) throw new Error('the provider no longer exposes a delete-files handler');

    await handler({ ids: ['/a.txt'] }, 'delete-files', {});

    expect(seen.init?.method).toBe('DELETE');
    expect(headerOf(seen.init)).toBe('application/json');
  });

  /**
   * An upload is multipart, and only the browser can write its boundary parameter. Setting
   * Content-Type here would produce a boundary-less header and the server would fail to
   * parse a body that is perfectly well formed.
   */
  it('leaves an upload unlabelled so the browser can set the multipart boundary', async () => {
    const seen = captureFetch();
    const provider = createFileManagerProvider();

    await provider.send('upload?id=%2F', 'POST', new FormData());

    expect(headerOf(seen.init)).toBeUndefined();
  });

  it('leaves a bodyless read unlabelled', async () => {
    const seen = captureFetch();
    const provider = createFileManagerProvider();

    await provider.loadFiles('');

    expect(seen.init?.method).toBe('GET');
    expect(headerOf(seen.init)).toBeUndefined();
  });

  it('lets an explicit header win over the default', async () => {
    const seen = captureFetch();
    const provider = createFileManagerProvider();

    await provider.send('files', 'DELETE', '{}', { 'Content-Type': 'application/problem+json' });

    expect(headerOf(seen.init)).toBe('application/problem+json');
  });

  /**
   * SVAR's own send logs a refused request to the console and resolves undefined, so the widget,
   * which has already dropped the files from its view, never learns the server stopped. Measured
   * on 2026-10-18: a delete failed part way and the operator saw an emptied folder and no word.
   */
  it('reports a refused write instead of swallowing it', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn(() =>
        Promise.resolve({
          ok: false,
          status: 400,
          json: () => Promise.resolve({ error: 'remove chat/a.go: boom' }),
        } as unknown as Response),
      ),
    );
    const failures: string[] = [];
    const provider = createFileManagerProvider();
    provider.onWriteFailed((message) => {
      failures.push(message);
    });
    const handler = provider.getHandlers()['delete-files']?.handler;
    if (!handler) throw new Error('the provider no longer exposes a delete-files handler');

    await expect(handler({ ids: ['/chat/a.go'] }, 'delete-files', {})).rejects.toThrow(
      'remove chat/a.go: boom',
    );
    expect(failures).toEqual(['remove chat/a.go: boom']);
  });
});

describe('wire helpers', () => {
  it('turns the wire date string into a Date the widget can sort on', () => {
    const entries = parseDates([
      { id: '/a.txt', name: 'a.txt', date: '2026-08-13T10:00:00Z' } as never,
    ]);
    expect(entries[0]?.date).toBeInstanceOf(Date);
  });

  it('leaves an entry whose date is already a Date alone', () => {
    const when = new Date('2026-08-13T10:00:00Z');
    const entries = parseDates([{ id: '/a.txt', name: 'a.txt', date: when }]);
    expect(entries[0]?.date).toBe(when);
  });

  it('encodes the id and asks for a download only when told to', () => {
    expect(directURL('/conta bilita/a.txt', false)).toBe(
      '/api/filemanager/direct?id=%2Fconta%20bilita%2Fa.txt',
    );
    expect(directURL('/a.txt', true)).toBe('/api/filemanager/direct?id=%2Fa.txt&download=true');
  });
});

// Without a render route the preview inlined the page itself and stopped at 256 KiB.
it('frames a page from the sealed render route', () => {
  expect(FILE_MANAGER_SOURCE.renderUrl?.('/chat/kpi & co.html')).toBe(
    '/api/filemanager/render?id=%2Fchat%2Fkpi%20%26%20co.html',
  );
});

describe('saveBeside', () => {
  function captureUpload(status = 200): { url: string; form: FormData | undefined } {
    const seen = { url: '', form: undefined as FormData | undefined };
    vi.stubGlobal(
      'fetch',
      vi.fn((url: string, init?: RequestInit) => {
        seen.url = url;
        seen.form = init?.body as FormData;
        return Promise.resolve(new Response('{}', { status }));
      }),
    );
    return seen;
  }

  it('writes over the object itself, under its own key', async () => {
    const seen = captureUpload();
    await saveBeside('/chat/c5d7.xlsx', new ArrayBuffer(4));
    expect(seen.url).toBe('/api/filemanager/upload?id=%2Fchat%2F');
    const file = seen.form?.get('file');
    expect(file instanceof File ? file.name : file).toBe('c5d7.xlsx');
  });

  it('saves a new name as a new file beside it', async () => {
    const seen = captureUpload();
    await saveBeside('/Fatture/2026/fattura_003.xlsx', new ArrayBuffer(4), 'fattura_003.pdf');
    expect(seen.url).toBe('/api/filemanager/upload?id=%2FFatture%2F2026%2F');
    const file = seen.form?.get('file');
    expect(file instanceof File ? file.name : file).toBe('fattura_003.pdf');
  });

  it('fails when the upload is refused', async () => {
    captureUpload(502);
    await expect(saveBeside('/chat/c5d7.xlsx', new ArrayBuffer(4))).rejects.toThrow('502');
  });
});
