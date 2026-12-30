import { act, cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react';
import { QueryClient, QueryClientProvider, useQuery } from '@tanstack/react-query';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { CRMFileLinks } from './CRMFileLinks';
import { CRMRichText } from './CRMRichText';
import i18n from '@/i18n/i18n';

const PATH = '/api/crm/media/f-1';
const OLD = `${PATH}?expires=100&signature=aa`;
const NEW = `${PATH}?expires=200&signature=bb`;

interface Saved {
  readonly href: string;
  readonly name: string;
}

function file(type: string, disposition = 'attachment; filename=offerta.pdf') {
  return new Response('bytes', {
    headers: { 'Content-Type': type, 'Content-Disposition': disposition },
  });
}

function refusal(status: number, error: string) {
  return new Response(JSON.stringify({ error }), { status });
}

function serve(answer: (url: string) => Response | Promise<Response>) {
  const fetch = vi.fn((input: string) => Promise.resolve(answer(input)));
  vi.stubGlobal('fetch', fetch);
  return fetch;
}

function show(href: string, client = new QueryClient()) {
  render(
    <QueryClientProvider client={client}>
      <CRMFileLinks>
        <a href={href} target="_blank" rel="noreferrer">
          offerta
        </a>
      </CRMFileLinks>
    </QueryClientProvider>,
  );
  return screen.getByRole('link', { name: 'offerta' });
}

let saved: Saved[] = [];
let createURL = vi.fn<() => string>();

beforeEach(async () => {
  Element.prototype.scrollIntoView = vi.fn();
  await act(() => i18n.changeLanguage('it'));
  saved = [];
  let made = 0;
  createURL = vi.fn(() => `blob:file-${String(++made)}`);
  URL.createObjectURL = createURL;
  URL.revokeObjectURL = vi.fn();
  vi.spyOn(HTMLAnchorElement.prototype, 'click').mockImplementation(function (
    this: HTMLAnchorElement,
  ) {
    saved.push({ href: this.href, name: this.download });
  });
});

afterEach(() => {
  vi.unstubAllGlobals();
  vi.restoreAllMocks();
  Reflect.deleteProperty(navigator, 'standalone');
  Reflect.deleteProperty(navigator, 'canShare');
  Reflect.deleteProperty(navigator, 'share');
});

describe('CRMFileLinks', () => {
  it('saves a document under the name the CRM gives, without leaving the page', async () => {
    const fetch = serve(() => file('application/pdf'));
    // false: the click's default, a new window, is prevented.
    expect(fireEvent.click(show(window.location.origin + OLD))).toBe(false);
    await waitFor(() => {
      expect(saved.map((s) => s.name)).toEqual(['offerta.pdf']);
      expect(saved[0]?.href).toMatch(/^blob:/);
    });
    expect(fetch).toHaveBeenCalledWith(
      OLD,
      expect.objectContaining({ credentials: 'same-origin' }),
    );
  });

  it('asks for the file once when it is tapped twice', async () => {
    let answer: (res: Response) => void = () => undefined;
    const fetch = serve(() => new Promise<Response>((resolve) => (answer = resolve)));
    const link = show(OLD);
    fireEvent.click(link);
    await waitFor(() => {
      expect(screen.getByRole('status').textContent).toBe('Preparazione…');
    });
    fireEvent.click(link);
    answer(file('application/pdf'));
    await waitFor(() => {
      expect(saved).toHaveLength(1);
    });
    expect(fetch).toHaveBeenCalledTimes(1);
  });

  it('keeps the last file tapped, and drops the one still on its way', async () => {
    const answers = new Map<string, (res: Response) => void>();
    const signals = new Map<string, AbortSignal | null | undefined>();
    vi.stubGlobal(
      'fetch',
      vi.fn(
        (url: string, init: RequestInit) =>
          new Promise<Response>((resolve) => {
            answers.set(url, resolve);
            signals.set(url, init.signal);
          }),
      ),
    );
    render(
      <QueryClientProvider client={new QueryClient()}>
        <CRMFileLinks>
          <a href="/api/crm/media/first">primo</a>
          <a href="/api/crm/media/second">secondo</a>
        </CRMFileLinks>
      </QueryClientProvider>,
    );
    fireEvent.click(screen.getByRole('link', { name: 'primo' }));
    await waitFor(() => {
      expect(answers.size).toBe(1);
    });
    fireEvent.click(screen.getByRole('link', { name: 'secondo' }));
    await waitFor(() => {
      expect(answers.size).toBe(2);
    });
    expect(signals.get('/api/crm/media/first')?.aborted).toBe(true);
    expect(signals.get('/api/crm/media/second')?.aborted).toBe(false);
    await act(async () => {
      answers.get('/api/crm/media/second')?.(
        file('application/pdf', 'attachment; filename=due.pdf'),
      );
      answers.get('/api/crm/media/first')?.(file('image/png', 'inline; filename=uno.png'));
      await new Promise((resolve) => setTimeout(resolve, 0));
    });
    await waitFor(() => {
      expect(saved.map((s) => s.name)).toEqual(['due.pdf']);
    });
    expect(screen.queryByRole('img')).toBeNull();
    expect(screen.queryByRole('alert')).toBeNull();
  });

  it('has its status in the page before there is anything to say', () => {
    show(OLD);
    expect(screen.getByRole('status').textContent).toBe('');
  });

  it.each([
    ['it', 'città.png: immagine mostrata sotto il testo.'],
    ['en', 'città.png is shown below the text.'],
  ])('says in %s that the picture appeared, once it is drawn', async (language, words) => {
    await act(() => i18n.changeLanguage(language));
    serve(() => file('image/png', "inline; filename*=utf-8''citt%C3%A0.png"));
    fireEvent.click(show(OLD));
    const status = screen.getByRole('status');
    const image = await screen.findByRole('img');
    expect(status.textContent).not.toBe(words);
    fireEvent.load(image);
    expect(status.textContent).toBe(words);
    expect(screen.getByRole('status')).toBe(status);
  });

  it('saves nothing for a note closed while its file was on the way', async () => {
    let answer: (res: Response) => void = () => undefined;
    serve(() => new Promise<Response>((resolve) => (answer = resolve)));
    fireEvent.click(show(OLD));
    await screen.findByText('Preparazione…');
    cleanup();
    await act(async () => {
      answer(file('application/pdf'));
      await new Promise((resolve) => setTimeout(resolve, 0));
    });
    expect(saved).toEqual([]);
    expect(createURL).not.toHaveBeenCalled();
  });

  it.each([
    ['another page', 'https://example.com/offerta'],
    ['another origin with the same path', `https://example.com${OLD}`],
    ['a longer path on this origin', '/api/crm/media/f-1/other'],
    ['the list itself', '/api/crm/media/'],
    ['a mail address', 'mailto:a@example.com'],
  ])('leaves %s to the browser', (_, href) => {
    const fetch = serve(() => file('application/pdf'));
    expect(fireEvent.click(show(href))).toBe(true);
    expect(fetch).not.toHaveBeenCalled();
  });

  it('shows an image in the page, with a way to save it', async () => {
    serve(() => file('image/png', "inline; filename=citta.png; filename*=utf-8''citt%C3%A0.png"));
    fireEvent.click(show(OLD));
    const image = await screen.findByRole('img', { name: 'città.png' });
    expect(image.getAttribute('src')).toBe('blob:file-1');
    expect(
      screen.getByRole('button', { name: 'Visualizza città.png a schermo intero' }),
    ).toBeTruthy();
    const save = screen.getByRole('link', { name: 'Scarica città.png' });
    expect(save.getAttribute('download')).toBe('città.png');
    expect(save.getAttribute('href')).toBe('blob:file-1');
    expect(saved).toEqual([]);
  });

  it('keeps only the save link when the image cannot be drawn', async () => {
    serve(() => file('image/heic', 'attachment; filename=foto.heic'));
    fireEvent.click(show(OLD));
    fireEvent.error(await screen.findByRole('img'));
    expect(screen.queryByRole('img')).toBeNull();
    expect(screen.getByRole('link', { name: 'Scarica foto.heic' })).toBeTruthy();
  });

  it('saves an SVG, never draws it', async () => {
    serve(() => file('image/svg+xml', 'attachment; filename=logo.svg'));
    fireEvent.click(show(OLD));
    await waitFor(() => {
      expect(saved.map((s) => s.name)).toEqual(['logo.svg']);
    });
    expect(screen.queryByRole('img')).toBeNull();
  });

  it('says an expired link, reads the note again once, and the next tap works', async () => {
    const client = new QueryClient();
    let reads = 0;
    function Note() {
      const note = useQuery({
        queryKey: ['crm', 'notes', 'linked'],
        queryFn: () => {
          reads += 1;
          return { body: `<a href="${(reads === 1 ? OLD : NEW).replace('&', '&amp;')}">x</a>` };
        },
      });
      return note.data === undefined ? null : <p>read</p>;
    }
    const fetch = serve((url) =>
      url === NEW ? file('application/pdf') : refusal(403, 'crm_media_expired'),
    );
    render(
      <QueryClientProvider client={client}>
        <Note />
      </QueryClientProvider>,
    );
    await screen.findByText('read');
    // The anchor keeps the old address, as the editor's does: it is seeded once.
    const link = show(OLD, client);
    fireEvent.click(link);
    expect((await screen.findByRole('alert')).textContent).toBe(
      'Il collegamento al file era scaduto. Toccalo di nuovo.',
    );
    expect(reads).toBe(2);
    fireEvent.click(link);
    await waitFor(() => {
      expect(saved).toHaveLength(1);
    });
    expect(fetch.mock.calls.map(([url]) => url)).toEqual([OLD, NEW]);
    expect(screen.queryByRole('alert')).toBeNull();
    expect(reads).toBe(2);
  });

  it.each([
    ['a file that is gone', 404, 'not_found', 'Questo file non c’è più.'],
    // A link the answer did not sign, as one to a file the cleaning took (W82).
    ['a link with no signature', 400, 'invalid_media', 'Questo file non c’è più.'],
    [
      'a CRM that does not answer',
      502,
      'crm_unreachable',
      'Il CRM non ha risposto. Riprova tra poco.',
    ],
  ])('says %s', async (_, status, error, words) => {
    serve(() => refusal(status, error));
    fireEvent.click(show(OLD));
    expect((await screen.findByRole('alert')).textContent).toBe(words);
    expect(saved).toEqual([]);
  });

  it('says a lost network', async () => {
    serve(() => Promise.reject(new TypeError('Failed to fetch')));
    fireEvent.click(show(OLD));
    expect((await screen.findByRole('alert')).textContent).not.toBe('');
    expect(saved).toEqual([]);
  });

  it('hands a document to the share sheet in the iOS app, on a second tap if it must', async () => {
    const share = vi.fn<(data: ShareData) => Promise<void>>();
    share.mockRejectedValueOnce(new DOMException('late', 'NotAllowedError'));
    share.mockResolvedValue(undefined);
    Object.assign(navigator, { standalone: true, canShare: () => true, share });
    // The share path reads the object URL again for the bytes.
    serve(() => file('application/pdf'));
    fireEvent.click(show(OLD));
    // Activation is unknown in jsdom, so the hook waits for the second tap, then for the third:
    // the sheet refuses the first one as lapsed.
    fireEvent.click(await screen.findByRole('button', { name: 'Salva' }));
    fireEvent.click(await screen.findByRole('button', { name: 'Salva' }));
    await waitFor(() => {
      expect(share).toHaveBeenCalledTimes(2);
    });
    expect(share.mock.calls[1]?.[0].files?.[0]?.name).toBe('offerta.pdf');
    expect(saved).toEqual([]);
  });

  it('is what a read-only rich text opens its file links with', async () => {
    serve(() => file('application/pdf'));
    render(
      <QueryClientProvider client={new QueryClient()}>
        <CRMRichText
          value={`<p><a href="${OLD.replace('&', '&amp;')}">offerta</a></p>`}
          label="Testo"
          className=""
        />
      </QueryClientProvider>,
    );
    expect(fireEvent.click(await screen.findByText('offerta'))).toBe(false);
    await waitFor(() => {
      expect(saved).toHaveLength(1);
    });
  });
});
