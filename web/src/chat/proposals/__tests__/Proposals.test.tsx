import { act, fireEvent, render, screen, within } from '@testing-library/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import i18n from '../../../i18n/i18n';
import { ExternalStoreChat } from '../../ExternalStoreChat';

// What Aura would start from, on the empty chat (spec 2026-12-27-proposals-design.md).

const MAIL = {
  id: 'a1',
  icon: 'mail',
  title: 'Posso rispondere a Mario Rossi',
  reason: 'Giovedì ti ha chiesto il prezzo dei ricambi.',
  button: 'Prepara la risposta',
  message: 'Prepara la risposta a Mario Rossi sul prezzo dei ricambi.',
};
const CAL = {
  id: 'b2',
  icon: 'calendar',
  title: 'Posso prepararti per le 15:00',
  reason: 'Vedi Officine Verdi.',
  button: 'Fammi il punto',
  message: 'Fammi il punto su Officine Verdi.',
};
const ODD = { ...CAL, id: 'c3', icon: 'volcano', title: 'Finiamo?', button: 'Cominciamo' };

const json = (body: unknown, status = 200) =>
  new Response(JSON.stringify(body), { status, headers: { 'Content-Type': 'application/json' } });
const never = () => new Promise<Response>(() => undefined);

interface Server {
  read?: () => Promise<Response>;
  leave?: () => Promise<Response>;
}

function serve({ read, leave }: Server = {}) {
  const calls = { reads: 0, left: [] as string[] };
  const list = read ?? (() => Promise.resolve(json({ items: [MAIL, CAL, ODD] })));
  const left = leave ?? (() => Promise.resolve(new Response(null, { status: 204 })));
  vi.stubGlobal(
    'fetch',
    vi.fn((input: RequestInfo | URL, init?: RequestInit) => {
      const url = typeof input === 'string' ? input : input instanceof URL ? input.href : input.url;
      if (url === '/api/proposals') {
        calls.reads += 1;
        return list();
      }
      if (url.startsWith('/api/proposals/')) {
        calls.left.push(`${init?.method ?? 'GET'} ${url}`);
        return left();
      }
      return Promise.resolve(json({}));
    }),
  );
  return calls;
}

function setPhone(phone: boolean) {
  vi.stubGlobal('matchMedia', (query: string) => ({
    matches: phone && query.includes('max-width'),
    media: query,
    addEventListener: () => undefined,
    removeEventListener: () => undefined,
  }));
}

function chat() {
  const ensureThread = vi.fn((_text: string) => Promise.resolve(''));
  const draft = vi.fn();
  const client = new QueryClient();
  const view = render(
    <QueryClientProvider client={client}>
      <ExternalStoreChat threadId="" onEnsureThread={ensureThread} onRequestDraftPrompt={draft} />
    </QueryClientProvider>,
  );
  return { ...view, ensureThread, draft };
}

function at<T>(list: readonly T[], index: number): T {
  const found = list[index];
  if (found === undefined) throw new Error(`nothing at ${String(index)}`);
  return found;
}
const settle = () =>
  act(async () => {
    await new Promise((resolve) => setTimeout(resolve, 20));
  });
const button = (name: string) => screen.getByRole('button', { name });
const notNow = () => screen.getAllByRole('button', { name: 'Non ora' });
const nth = (index: number) => at(notNow(), index);
const starters = () => screen.queryByRole('button', { name: 'Cerca un argomento' });
const figure = () => screen.queryByTestId('empty-figure');

beforeEach(async () => {
  await i18n.changeLanguage('it');
  setPhone(false);
  vi.stubGlobal('CSS', { escape: (value: string) => value });
  vi.spyOn(console, 'warn').mockImplementation(() => undefined);
});
afterEach(async () => {
  localStorage.clear();
  vi.unstubAllGlobals();
  vi.restoreAllMocks();
  await act(async () => {
    await i18n.changeLanguage('en');
  });
});

describe('the proposals on the empty chat', () => {
  it('shows each with its title, reason, button and Non ora, in keyboard order', async () => {
    const calls = serve();
    chat();
    expect(await screen.findByText(MAIL.title)).toBeInTheDocument();
    expect(screen.getByText('Oggi partirei da qui.')).toBeInTheDocument();
    const rows = within(screen.getByRole('list', { name: 'Suggerimenti' })).getAllByRole(
      'listitem',
    );
    expect(rows).toHaveLength(3);
    for (const [index, item] of [MAIL, CAL, ODD].entries()) {
      const element = at(rows, index);
      const row = within(element);
      expect(row.getByText(item.title)).toBeInTheDocument();
      expect(row.getByText(item.reason)).toBeInTheDocument();
      expect(row.getAllByRole('button').map((b) => b.textContent)).toEqual([
        item.button,
        'Non ora',
      ]);
      expect(row.getByRole('button', { name: 'Non ora' })).toHaveAccessibleDescription(item.title);
      // An icon it does not know is still drawn.
      expect(element.querySelector('svg')).not.toBeNull();
    }
    expect(starters()).toBeNull();
    expect(calls.reads).toBe(1);
  });

  it('speaks English too', async () => {
    await i18n.changeLanguage('en');
    serve();
    chat();
    expect(await screen.findByText('Today I would start here.')).toBeInTheDocument();
    expect(screen.getAllByRole('button', { name: 'Not now' })).toHaveLength(3);
  });

  it('does not ask again on focus or reconnect', async () => {
    const calls = serve();
    chat();
    await screen.findByText(MAIL.title);
    window.dispatchEvent(new Event('focus'));
    window.dispatchEvent(new Event('visibilitychange'));
    window.dispatchEvent(new Event('online'));
    await settle();
    expect(calls.reads).toBe(1);
  });

  it('asks again at the next opening', async () => {
    const calls = serve();
    const first = chat();
    await screen.findByText(MAIL.title);
    first.unmount();
    chat();
    await screen.findByText(MAIL.title);
    expect(calls.reads).toBe(2);
  });

  it.each([
    ['none', "Per ora non c'è niente che ti aspetti.", 200],
    ['an error', "Scrivi qui sotto, o parti da un'idea.", 503],
  ])('shows the starters as rows on %s', async (_name, line, status) => {
    const calls = serve({ read: () => Promise.resolve(json({ items: [] }, status)) });
    const { draft } = chat();
    expect(await screen.findByText(line)).toBeInTheDocument();
    for (const name of [
      'Cerca un argomento',
      'Analizza un file',
      'Crea un documento',
      "Automatizza un'attività",
    ])
      expect(button(name)).toBeInTheDocument();
    fireEvent.click(button('Cerca un argomento'));
    expect(draft).toHaveBeenCalledWith('Cerca [argomento] e confronta le fonti più affidabili.');
    await settle();
    expect(calls.reads).toBe(1);
  });

  it('gives up after a second, and what arrives later waits for the next opening', async () => {
    let answer: (response: Response) => void = () => undefined;
    serve({ read: () => new Promise((resolve) => (answer = resolve)) });
    chat();
    await settle();
    expect(starters()).toBeNull();
    expect(
      await screen.findByRole('button', { name: 'Cerca un argomento' }, { timeout: 2000 }),
    ).toBeInTheDocument();
    answer(json({ items: [MAIL] }));
    await settle();
    expect(screen.queryByText(MAIL.title)).toBeNull();
    expect(starters()).toBeInTheDocument();
  });

  it('a tap leaves the proposal and then sends its sentence, once', async () => {
    const calls = serve();
    const { ensureThread } = chat();
    await screen.findByText(MAIL.title);
    const go = button(MAIL.button);
    fireEvent.click(go);
    fireEvent.click(go);
    await settle();
    expect(calls.left).toEqual(['POST /api/proposals/a1/leave']);
    expect(ensureThread).toHaveBeenCalledExactlyOnceWith(MAIL.message);
  });

  it('reads the list again on 404 and sends nothing', async () => {
    let items = [MAIL, CAL];
    const calls = serve({
      read: () => Promise.resolve(json({ items })),
      leave: () => {
        items = [CAL];
        return Promise.resolve(new Response('no such proposal', { status: 404 }));
      },
    });
    const { ensureThread } = chat();
    await screen.findByText(MAIL.title);
    fireEvent.click(button(MAIL.button));
    await settle();
    expect(screen.queryByText(MAIL.title)).toBeNull();
    expect(screen.getByText(CAL.title)).toBeInTheDocument();
    expect(calls.reads).toBe(2);
    expect(ensureThread).not.toHaveBeenCalled();
  });

  it('sends nothing on 500 and lets the person tap again', async () => {
    const calls = serve({ leave: () => Promise.resolve(new Response('', { status: 500 })) });
    const { ensureThread } = chat();
    await screen.findByText(MAIL.title);
    fireEvent.click(button(MAIL.button));
    await settle();
    fireEvent.click(button(MAIL.button));
    await settle();
    expect(calls.left).toHaveLength(2);
    expect(ensureThread).not.toHaveBeenCalled();
  });

  it('takes no second tap while the first is unanswered, and typing still works', async () => {
    const calls = serve({ leave: never });
    const { ensureThread } = chat();
    await screen.findByText(MAIL.title);
    fireEvent.click(button(MAIL.button));
    fireEvent.click(button(CAL.button));
    fireEvent.click(nth(1));
    await settle();
    expect(calls.left).toHaveLength(1);
    expect(screen.getByRole('textbox')).not.toBeDisabled();
    expect(ensureThread).not.toHaveBeenCalled();
  });

  it('sends nothing when the person has left the page meanwhile', async () => {
    let answer: (response: Response) => void = () => undefined;
    serve({ leave: () => new Promise((resolve) => (answer = resolve)) });
    const { ensureThread, unmount } = chat();
    await screen.findByText(MAIL.title);
    fireEvent.click(button(MAIL.button));
    unmount();
    answer(new Response(null, { status: 204 }));
    await settle();
    expect(ensureThread).not.toHaveBeenCalled();
  });

  it('sends only what the person wrote when they send before the leave is answered', async () => {
    let answer: (response: Response) => void = () => undefined;
    serve({ leave: () => new Promise((resolve) => (answer = resolve)) });
    const { ensureThread } = chat();
    await screen.findByText(MAIL.title);
    fireEvent.click(button(MAIL.button));
    const box = screen.getByRole('textbox');
    fireEvent.change(box, { target: { value: 'Un’altra cosa' } });
    fireEvent.keyDown(box, { key: 'Enter' });
    await settle();
    answer(new Response(null, { status: 204 }));
    await settle();
    expect(ensureThread).toHaveBeenCalledExactlyOnceWith('Un’altra cosa');
  });

  it('Non ora removes its row only, without reading again or sending', async () => {
    const calls = serve();
    const { ensureThread } = chat();
    await screen.findByText(MAIL.title);
    fireEvent.click(nth(1));
    await settle();
    expect(calls.left).toEqual(['POST /api/proposals/b2/leave']);
    expect(screen.queryByText(CAL.title)).toBeNull();
    expect(screen.getByText(MAIL.title)).toBeInTheDocument();
    expect(screen.getByText(ODD.title)).toBeInTheDocument();
    expect(calls.reads).toBe(1);
    expect(ensureThread).not.toHaveBeenCalled();
  });

  it('ignores the second half of a double tap, which lands on the row that moved up', async () => {
    const calls = serve();
    chat();
    await screen.findByText(MAIL.title);
    fireEvent.click(nth(0), { detail: 1 });
    await settle();
    fireEvent.click(nth(0), { detail: 2 });
    await settle();
    expect(calls.left).toEqual(['POST /api/proposals/a1/leave']);
  });

  it('says there is nothing once the last one is set aside', async () => {
    serve({ read: () => Promise.resolve(json({ items: [MAIL] })) });
    chat();
    await screen.findByText(MAIL.title);
    fireEvent.click(button('Non ora'));
    expect(await screen.findByText("Per ora non c'è niente che ti aspetti.")).toBeInTheDocument();
    expect(starters()).toBeInTheDocument();
  });

  it('hides the figure on a phone only when there are proposals', async () => {
    setPhone(true);
    serve();
    const first = chat();
    await screen.findByText(MAIL.title);
    expect(figure()).toBeNull();
    first.unmount();
    serve({ read: () => Promise.resolve(json({ items: [] })) });
    chat();
    await screen.findByRole('button', { name: 'Cerca un argomento' });
    expect(figure()).toBeInTheDocument();
  });

  it('keeps the figure on a computer with proposals', async () => {
    serve();
    chat();
    await screen.findByText(MAIL.title);
    expect(figure()).toBeInTheDocument();
  });
});
