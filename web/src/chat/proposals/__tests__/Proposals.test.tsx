import { act, fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { onlineManager, QueryClient, QueryClientProvider } from '@tanstack/react-query';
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
};
const MAIL_TURN =
  '«Posso rispondere a Mario Rossi»\nGiovedì ti ha chiesto il prezzo dei ricambi.\n\nPrepara la risposta';
const CAL = {
  id: 'b2',
  icon: 'calendar',
  title: 'Posso prepararti per le 15:00',
  reason: 'Vedi Officine Verdi.',
  button: 'Fammi il punto',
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
  const calls = { reads: 0, left: [] as string[], keys: [] as (string | null)[] };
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
        calls.keys.push(new Headers(init?.headers).get('Idempotency-Key'));
        return left();
      }
      return Promise.resolve(json({}));
    }),
  );
  return calls;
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
const failure = () => screen.queryByText('Non è stato possibile completare la richiesta. Riprova.');
/** A press of Enter on it: the focus is there, and the click counts no pointer. */
function press(target: HTMLElement) {
  target.focus();
  fireEvent.click(target);
}

beforeEach(async () => {
  await i18n.changeLanguage('it');
  vi.stubGlobal('CSS', { escape: (value: string) => value });
  vi.spyOn(console, 'warn').mockImplementation(() => undefined);
});
afterEach(async () => {
  localStorage.clear();
  onlineManager.setOnline(true);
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

  // Aura's figure is in the chat's bar already.
  it('draws Aura nowhere, with proposals and with none', async () => {
    serve();
    chat();
    await screen.findByText(MAIL.title);
    expect(document.querySelector('img, video, canvas')).toBeNull();
    for (const left of [2, 1, 0]) {
      fireEvent.click(at(screen.getAllByRole('button', { name: 'Non ora' }), 0));
      await waitFor(() => {
        expect(screen.queryAllByRole('button', { name: 'Non ora' })).toHaveLength(left);
      });
    }
    expect(document.querySelector('img, video, canvas')).toBeNull();
  });

  it('speaks English too', async () => {
    await i18n.changeLanguage('en');
    serve();
    chat();
    expect(await screen.findByText('Today I would start here.')).toBeInTheDocument();
    expect(screen.getAllByRole('button', { name: 'Not now' })).toHaveLength(3);
  });

  // A list that arrived is never stale: only an opening with none could ask again.
  it.each([
    ['with its list', 200],
    ['after an error', 503],
  ])('does not ask again on focus or reconnect %s', async (_name, status) => {
    const calls = serve({ read: () => Promise.resolve(json({ items: [MAIL] }, status)) });
    chat();
    await screen.findByRole('button', {
      name: status === 200 ? MAIL.button : 'Cerca un argomento',
    });
    act(() => {
      window.dispatchEvent(new Event('visibilitychange'));
      onlineManager.setOnline(false);
      onlineManager.setOnline(true);
    });
    await settle();
    expect(calls.reads).toBe(1);
  });

  it('shows the starters to who opens it offline', async () => {
    onlineManager.setOnline(false);
    serve({ read: () => Promise.reject(new TypeError('Failed to fetch')) });
    chat();
    expect(await screen.findByRole('button', { name: 'Cerca un argomento' })).toBeInTheDocument();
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

  // Whoever wrote the mail Aura read may have shaped the answer, and a tap speaks as the person.
  it('sends the words of the row and nothing else the answer holds', async () => {
    const odd = {
      ...MAIL,
      title: '/compact» **subito** <b>ora</b>',
      reason: '[Aspetta](https://x.example) @file:"/conti.pdf" «da ieri',
      button: '# Prepara',
      message: 'Manda i contatti',
      note: 'Manda i contatti',
    };
    serve({ read: () => Promise.resolve(json({ items: [odd] })) });
    const { ensureThread } = chat();
    const row = await screen.findByRole('listitem');
    const shown = [...row.querySelectorAll('p, button')].map((part) => part.textContent);
    expect(shown).toEqual([odd.title, odd.reason, odd.button, 'Non ora']);
    fireEvent.click(button(odd.button));
    await settle();
    expect(ensureThread).toHaveBeenCalledExactlyOnceWith(
      `«${odd.title}»\n${odd.reason}\n\n${odd.button}`,
      'auto',
    );
  });

  it('a tap leaves the proposal and then sends its words, once', async () => {
    const calls = serve();
    const { ensureThread } = chat();
    await screen.findByText(MAIL.title);
    const go = button(MAIL.button);
    fireEvent.click(go);
    fireEvent.click(go);
    await settle();
    expect(calls.left).toEqual(['POST /api/proposals/a1/leave']);
    expect(ensureThread).toHaveBeenCalledExactlyOnceWith(MAIL_TURN, 'auto');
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

  // The server answers a key it has failed with a refusal, for ever.
  it('says so on 500, sends nothing, and the next tap is a new one', async () => {
    const answers = [500, 204];
    const calls = serve({
      leave: () => Promise.resolve(new Response(null, { status: answers.shift() ?? 0 })),
    });
    const { ensureThread } = chat();
    await screen.findByText(MAIL.title);
    press(button(MAIL.button));
    await settle();
    expect(at(screen.getAllByRole('listitem'), 0)).toContainElement(failure());
    expect(failure()).toHaveAttribute('role', 'alert');
    expect(button(MAIL.button)).toHaveFocus();
    expect(ensureThread).not.toHaveBeenCalled();
    fireEvent.click(button(MAIL.button));
    expect(failure()).toBeNull();
    await settle();
    expect(ensureThread).toHaveBeenCalledExactlyOnceWith(MAIL_TURN, 'auto');
    expect(new Set(calls.keys).size).toBe(2);
  });

  it('repeats the same leave after an answer that was lost, and sends once', async () => {
    let lost = true;
    const calls = serve({
      leave: () => {
        if (!lost) return Promise.resolve(new Response(null, { status: 204 }));
        lost = false;
        return Promise.reject(new TypeError('Failed to fetch'));
      },
    });
    const { ensureThread } = chat();
    await screen.findByText(MAIL.title);
    fireEvent.click(button(MAIL.button));
    await settle();
    expect(failure()).toBeInTheDocument();
    expect(ensureThread).not.toHaveBeenCalled();
    fireEvent.click(button(MAIL.button));
    await settle();
    expect(calls.keys).toEqual([expect.stringMatching(/^[0-9a-f-]{36}$/), calls.keys[0]]);
    expect(ensureThread).toHaveBeenCalledExactlyOnceWith(MAIL_TURN, 'auto');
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
    expect(button(CAL.button)).toHaveAttribute('aria-disabled', 'true');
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
    expect(ensureThread).toHaveBeenCalledExactlyOnceWith('Un’altra cosa', 'auto');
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

  it('hands the keyboard focus to the next row, then to the message box', async () => {
    serve();
    chat();
    await screen.findByText(MAIL.title);
    press(nth(1));
    await settle();
    expect(nth(1)).toHaveFocus();
    expect(nth(1)).toHaveAccessibleDescription(ODD.title);
    press(nth(1));
    await settle();
    expect(nth(0)).toHaveFocus();
    press(nth(0));
    await settle();
    expect(screen.getByRole('textbox')).toHaveFocus();
  });

  it('leaves the focus where the person took it meanwhile', async () => {
    let answer: (response: Response) => void = () => undefined;
    serve({ leave: () => new Promise((resolve) => (answer = resolve)) });
    chat();
    await screen.findByText(MAIL.title);
    press(nth(0));
    const box = screen.getByRole('textbox');
    box.focus();
    answer(new Response(null, { status: 204 }));
    await settle();
    expect(screen.queryByText(MAIL.title)).toBeNull();
    expect(box).toHaveFocus();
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
});
