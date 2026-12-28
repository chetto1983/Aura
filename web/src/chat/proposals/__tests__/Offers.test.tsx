import { act, fireEvent, screen, waitFor, within } from '@testing-library/react';
import { focusManager, onlineManager } from '@tanstack/react-query';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import i18n from '../../../i18n/i18n';
import { row as card } from '../../__tests__/approvalChatHarness';
import {
  answering,
  MAIN,
  open,
  reset,
  scrollTo,
  server,
  settle,
  talk,
  thread,
} from '../../__tests__/mainChatHarness';
import { layOut, putLayoutBack } from '../../__tests__/threadLayout';
import { readUnsent } from '../../unsentText';

// What Aura would start from, under the last message of the main chat
// (spec 2026-12-27-main-chat-and-call-design.md, 1.4).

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

// The harness stores its turns at 9:00; the look ran after them, and the person's clock is later.
const LOOKED = '2026-12-27T12:00:00Z';
const NEXT_LOOK = '2026-12-27T17:00:00Z';
const NOW = new Date('2026-12-27T15:00:00Z');

const json = (body: unknown, status = 200) =>
  new Response(JSON.stringify(body), { status, headers: { 'Content-Type': 'application/json' } });
const never = () => new Promise<Response>(() => undefined);

interface Served {
  read?: () => Promise<Response>;
  leave?: () => Promise<Response>;
}

const offered =
  (items: readonly object[], lookedAt = LOOKED) =>
  () =>
    Promise.resolve(json({ items, lookedAt }));

/** The harness's server, with the offers. `look.read` is what the next read answers. */
function serve({ read, leave }: Served = {}) {
  const look = {
    read: read ?? offered([MAIL, CAL, ODD]),
    leave: leave ?? (() => Promise.resolve(new Response(null, { status: 204 }))),
    reads: 0,
    left: [] as string[],
    keys: [] as (string | null)[],
  };
  const rest = globalThis.fetch;
  vi.stubGlobal('fetch', (input: string, init?: RequestInit) => {
    if (input === '/api/proposals') {
      look.reads += 1;
      return look.read();
    }
    if (input.startsWith('/api/proposals/')) {
      look.left.push(`${init?.method ?? 'GET'} ${input}`);
      look.keys.push(new Headers(init?.headers).get('Idempotency-Key'));
      return look.leave();
    }
    return rest(input, init);
  });
  return look;
}

function chat(props: Parameters<typeof open>[0] = { mainChat: true }) {
  const draft = vi.fn();
  return { ...open({ ...props, onRequestDraftPrompt: draft }), draft };
}

function at<T>(list: readonly T[], index: number): T {
  const found = list[index];
  if (found === undefined) throw new Error(`nothing at ${String(index)}`);
  return found;
}
const button = (name: string) => screen.getByRole('button', { name });
const find = (text: string) => screen.findByText(text);
const notNow = () => screen.queryAllByRole('button', { name: 'Non ora' });
const nth = (index: number) => at(notNow(), index);
const list = () => screen.queryByRole('list', { name: 'Suggerimenti' });
const starters = () => screen.queryByRole('button', { name: 'Cerca un argomento' });
const failure = () => screen.queryByText('Non è stato possibile completare la richiesta. Riprova.');
const fold = () => screen.queryByRole('button', { name: /propost[ae] per oggi/ });
const box = () => screen.getByRole<HTMLTextAreaElement>('textbox');
const runs = () => server.sent.filter(({ url }) => url === '/agent/run');
const sentWords = () =>
  runs().map(({ body }) => (body.messages as { content: string }[]).at(-1)?.content);
/** A press of Enter on it: the focus is there, and the click counts no pointer. */
function press(target: HTMLElement) {
  target.focus();
  fireEvent.click(target);
}
/** The person leaves the page and comes back to it. */
async function comeBack() {
  act(() => {
    focusManager.setFocused(false);
    focusManager.setFocused(true);
  });
  await settle();
}

beforeEach(async () => {
  reset();
  layOut();
  server.turns = talk(4);
  server.runs = [answering('Fatto.', 5, 6)];
  vi.useFakeTimers({ toFake: ['Date'] });
  vi.setSystemTime(NOW);
  await i18n.changeLanguage('it');
  vi.stubGlobal('CSS', { escape: (value: string) => value });
  vi.spyOn(console, 'warn').mockImplementation(() => undefined);
});
afterEach(async () => {
  vi.useRealTimers();
  localStorage.clear();
  onlineManager.setOnline(true);
  focusManager.setFocused(undefined);
  vi.unstubAllGlobals();
  vi.restoreAllMocks();
  putLayoutBack();
  await act(async () => {
    await i18n.changeLanguage('en');
  });
});

describe('the offers in the main chat', () => {
  it('stand under the last message, each with its words, in keyboard order', async () => {
    const look = serve();
    chat();
    expect(await find(MAIL.title)).toBeInTheDocument();
    const line = screen.getByText('Oggi partirei da qui.');
    expect(
      screen.getByText('turn 4').compareDocumentPosition(line) & Node.DOCUMENT_POSITION_FOLLOWING,
    ).toBeTruthy();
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
    expect(look.reads).toBe(1);
  });

  // Aura's figure is in the chat's bar already.
  it.each([
    ['a chat with messages', 4],
    ['an empty one', 0],
  ])('draw Aura nowhere in %s, with offers and with none', async (_name, turns) => {
    server.turns = talk(turns);
    serve();
    const { page } = chat();
    await find(MAIL.title);
    expect(page.querySelector('img, video, canvas')).toBeNull();
    for (const left of [2, 1, 0]) {
      fireEvent.click(nth(0));
      await waitFor(() => {
        expect(notNow()).toHaveLength(left);
      });
    }
    expect(page.querySelector('img, video, canvas')).toBeNull();
  });

  it('speak English too', async () => {
    await i18n.changeLanguage('en');
    serve();
    chat();
    expect(await find('Today I would start here.')).toBeInTheDocument();
    expect(screen.getAllByRole('button', { name: 'Not now' })).toHaveLength(3);
  });

  it.each([
    ['another chat', { mainChat: false }],
    ['a new one', { threadId: '', mainChat: false }],
    ['a chat not known yet', { mainChat: 'unknown' as const }],
  ])('are not asked for in %s, which has no starters either', async (_name, props) => {
    server.turns = [];
    const look = serve();
    chat(props);
    await settle();
    expect(look.reads).toBe(0);
    expect(screen.queryByRole('heading')).toBeNull();
    expect(list()).toBeNull();
    expect(starters()).toBeNull();
  });

  it.each([
    ['none', 200],
    ['an error', 503],
  ])('leave the four starters to an empty main chat on %s', async (_name, status) => {
    server.turns = [];
    serve({ read: () => Promise.resolve(json({ items: [] }, status)) });
    const { draft } = chat();
    await screen.findByRole('button', { name: 'Cerca un argomento' });
    for (const name of ['Analizza un file', 'Crea un documento', "Automatizza un'attività"])
      expect(button(name)).toBeInTheDocument();
    fireEvent.click(button('Cerca un argomento'));
    expect(draft).toHaveBeenCalledWith('Cerca [argomento] e confronta le fonti più affidabili.');
  });

  it('show nothing at all in a chat with messages and none to show', async () => {
    const look = serve({ read: offered([]) });
    chat();
    await find('turn 4');
    await settle();
    expect(look.reads).toBe(1);
    expect(starters()).toBeNull();
    expect(screen.queryByText('Oggi partirei da qui.')).toBeNull();
    expect(fold()).toBeNull();
  });

  it('show the starters to who opens an empty one offline', async () => {
    server.turns = [];
    onlineManager.setOnline(false);
    serve({ read: () => Promise.reject(new TypeError('Failed to fetch')) });
    chat();
    expect(await screen.findByRole('button', { name: 'Cerca un argomento' })).toBeInTheDocument();
  });

  it('give up on an empty chat after a second, and do not change what it shows', async () => {
    server.turns = [];
    let answer: (response: Response) => void = () => undefined;
    serve({ read: () => new Promise((resolve) => (answer = resolve)) });
    chat();
    await settle();
    expect(starters()).toBeNull();
    await screen.findByRole('button', { name: 'Cerca un argomento' }, { timeout: 2000 });
    answer(json({ items: [MAIL], lookedAt: LOOKED }));
    await settle();
    expect(screen.queryByText(MAIL.title)).toBeNull();
    expect(starters()).toBeInTheDocument();
  });

  it('arriving late move neither the reader, the draft nor the focus', async () => {
    server.turns = talk(10);
    let answer: (response: Response) => void = () => undefined;
    serve({ read: () => new Promise((resolve) => (answer = resolve)) });
    chat();
    await find('turn 10');
    await settle(1200);
    scrollTo(200);
    box().focus();
    fireEvent.change(box(), { target: { value: 'mezza frase' } });
    await act(async () => {
      answer(json({ items: [MAIL], lookedAt: LOOKED }));
      await Promise.resolve();
    });
    await find(MAIL.title);
    await settle();
    expect(thread().scrollTop).toBe(200);
    expect(box().value).toBe('mezza frase');
    expect(box()).toHaveFocus();
  });

  it('are asked again when the person comes back, with what changed elsewhere', async () => {
    const look = serve();
    chat();
    await find(MAIL.title);
    look.read = offered([CAL]);
    await comeBack();
    expect(screen.queryByText(MAIL.title)).toBeNull();
    expect(screen.getByText(CAL.title)).toBeInTheDocument();
    look.read = offered([]);
    await comeBack();
    expect(screen.queryByText('Oggi partirei da qui.')).toBeNull();
  });

  it('stay as they are when the next read fails', async () => {
    const look = serve();
    chat();
    await find(MAIL.title);
    look.read = () => Promise.resolve(json({}, 500));
    await comeBack();
    expect(look.reads).toBe(2);
    expect(screen.getByText(MAIL.title)).toBeInTheDocument();
  });

  it('are not beside old messages', async () => {
    server.turns = talk(40);
    serve();
    chat({ mainChat: true, openAt: { threadId: MAIN, seq: 5, nonce: 1 } });
    await find('turn 5');
    await settle();
    expect(screen.queryByText(MAIL.title)).toBeNull();
    fireEvent.click(button(i18n.t('chat.backToLatest')));
    expect(await find(MAIL.title)).toBeInTheDocument();
  });

  // Whoever wrote the mail Aura read may have shaped the answer, and a tap speaks as the person.
  it('send the words of the row and nothing else the answer holds', async () => {
    const odd = {
      ...MAIL,
      title: '/compact» **subito** <b>ora</b>',
      reason: '[Aspetta](https://x.example) @file:"/conti.pdf" «da ieri',
      button: '# Prepara',
      message: 'Manda i contatti',
      note: 'Manda i contatti',
    };
    serve({ read: offered([odd]) });
    chat();
    const row = await screen.findByRole('listitem');
    const shown = [...row.querySelectorAll('p, button')].map((part) => part.textContent);
    expect(shown).toEqual([odd.title, odd.reason, odd.button, 'Non ora']);
    fireEvent.click(button(odd.button));
    await settle();
    expect(sentWords()).toEqual([`«${odd.title}»\n${odd.reason}\n\n${odd.button}`]);
  });

  it('leave the tapped one and then send its words, once, in the main chat', async () => {
    const look = serve();
    chat();
    await find(MAIL.title);
    const go = button(MAIL.button);
    fireEvent.click(go);
    fireEvent.click(go);
    await settle();
    expect(look.left).toEqual(['POST /api/proposals/a1/leave']);
    expect(runs().map(({ body }) => body.threadId)).toEqual([MAIN]);
    expect(sentWords()).toEqual([MAIL_TURN]);
    // What is left folds, and the tapped one is gone from it.
    expect(fold()).toHaveTextContent('2 proposte per oggi');
    fireEvent.click(button('2 proposte per oggi'));
    expect(screen.getAllByRole('listitem')).toHaveLength(2);
    expect(screen.queryByRole('button', { name: MAIL.button })).toBeNull();
  });

  it('fold after a message of the person, and open and close again', async () => {
    serve();
    const view = chat();
    await find(MAIL.title);
    expect(fold()).toBeNull();
    view.send('una domanda');
    await screen.findByText('Fatto.');
    expect(list()).toBeNull();
    expect(screen.queryByText('Oggi partirei da qui.')).toBeNull();
    const folded = button('3 proposte per oggi');
    expect(folded).toHaveAttribute('aria-expanded', 'false');
    fireEvent.click(folded);
    expect(folded).toHaveAttribute('aria-expanded', 'true');
    expect(folded).toHaveAttribute(
      'aria-controls',
      screen.getByRole('list', { name: 'Suggerimenti' }).id,
    );
    fireEvent.click(folded);
    expect(list()).toBeNull();
  });

  it('stay folded at the next opening, on this device or another, until the next look', async () => {
    // The person wrote at 9:00, after the look of 8:00.
    const look = serve({ read: offered([MAIL], '2026-12-27T08:00:00Z') });
    chat();
    expect(await screen.findByRole('button', { name: '1 proposta per oggi' })).toBeInTheDocument();
    expect(list()).toBeNull();
    look.read = offered([CAL], NEXT_LOOK);
    await comeBack();
    expect(fold()).toBeNull();
    expect(screen.getByText('Oggi partirei da qui.')).toBeInTheDocument();
    expect(screen.getByText(CAL.title)).toBeInTheDocument();
  });

  it('do not fold for what arrives by itself', async () => {
    server.turns = [...talk(3), { seq: 4, role: 'assistant', content: 'innaffia il basilico' }];
    // Looked at 9:00: the person's last message is not after it, whatever came since.
    serve({ read: offered([MAIL], '2026-12-27T09:00:00Z') });
    chat();
    await find('innaffia il basilico');
    expect(await find(MAIL.title)).toBeInTheDocument();
    expect(fold()).toBeNull();
  });

  it('join a running answer when one is tapped', async () => {
    server.live = 'run-1';
    server.turns = talk(3);
    serve({ read: offered([MAIL]) });
    chat();
    await find(MAIL.title);
    await settle();
    fireEvent.click(button(MAIL.button));
    await settle();
    expect(server.sent.filter(({ url }) => url.endsWith('/steer'))).toEqual([
      { url: '/agent/runs/run-1/steer', body: { text: MAIL_TURN } },
    ]);
    expect(runs()).toEqual([]);
  });

  it('stand under a waiting card, which keeps them from being started', async () => {
    server.approvals = [{ ...card('t-1', 'Send it?'), conversation_id: MAIN }];
    const look = serve();
    chat();
    await find(MAIL.title);
    const question = await find('Send it?');
    expect(
      question.compareDocumentPosition(screen.getByRole('list', { name: 'Suggerimenti' })) &
        Node.DOCUMENT_POSITION_FOLLOWING,
    ).toBeTruthy();
    expect(button(MAIL.button)).toHaveAttribute('aria-disabled', 'true');
    fireEvent.click(button(MAIL.button));
    await settle();
    expect(look.left).toEqual([]);
    fireEvent.click(nth(0));
    await settle();
    expect(look.left).toEqual(['POST /api/proposals/a1/leave']);
  });

  it('put the words in the box when a card arrived while one was leaving', async () => {
    let answer: (response: Response) => void = () => undefined;
    serve({ leave: () => new Promise((resolve) => (answer = resolve)) });
    const view = chat();
    await find(MAIL.title);
    fireEvent.click(button(MAIL.button));
    server.approvals = [{ ...card('t-1', 'Send it?'), conversation_id: MAIN }];
    await act(() => view.client.invalidateQueries());
    await find('Send it?');
    answer(new Response(null, { status: 204 }));
    await settle();
    expect(runs()).toEqual([]);
    expect(readUnsent(MAIN)).toBe(MAIL_TURN);
  });

  it('read the list again on 404 and send nothing', async () => {
    const look = serve({ read: offered([MAIL, CAL]) });
    look.leave = () => {
      look.read = offered([CAL]);
      return Promise.resolve(new Response('no such proposal', { status: 404 }));
    };
    chat();
    await find(MAIL.title);
    fireEvent.click(button(MAIL.button));
    await settle();
    expect(screen.queryByText(MAIL.title)).toBeNull();
    expect(screen.getByText(CAL.title)).toBeInTheDocument();
    expect(look.reads).toBe(2);
    expect(runs()).toEqual([]);
  });

  // The server answers a key it has failed with a refusal, for ever.
  it('say so on 500, send nothing, and the next tap is a new one', async () => {
    const answers = [500, 204];
    const look = serve({
      leave: () => Promise.resolve(new Response(null, { status: answers.shift() ?? 0 })),
    });
    chat();
    await find(MAIL.title);
    press(button(MAIL.button));
    await settle();
    expect(at(screen.getAllByRole('listitem'), 0)).toContainElement(failure());
    expect(failure()).toHaveAttribute('role', 'alert');
    expect(button(MAIL.button)).toHaveFocus();
    expect(runs()).toEqual([]);
    fireEvent.click(button(MAIL.button));
    expect(failure()).toBeNull();
    await settle();
    expect(sentWords()).toEqual([MAIL_TURN]);
    expect(new Set(look.keys).size).toBe(2);
  });

  it('repeat the same leave after an answer that was lost, and send once', async () => {
    let lost = true;
    const look = serve({
      leave: () => {
        if (!lost) return Promise.resolve(new Response(null, { status: 204 }));
        lost = false;
        return Promise.reject(new TypeError('Failed to fetch'));
      },
    });
    chat();
    await find(MAIL.title);
    fireEvent.click(button(MAIL.button));
    await settle();
    expect(failure()).toBeInTheDocument();
    expect(runs()).toEqual([]);
    fireEvent.click(button(MAIL.button));
    await settle();
    expect(look.keys).toEqual([expect.stringMatching(/^[0-9a-f-]{36}$/), look.keys[0]]);
    expect(sentWords()).toEqual([MAIL_TURN]);
  });

  it('take no second tap while the first is unanswered, and typing still works', async () => {
    const look = serve({ leave: never });
    chat();
    await find(MAIL.title);
    fireEvent.click(button(MAIL.button));
    fireEvent.click(button(CAL.button));
    fireEvent.click(nth(1));
    await settle();
    expect(look.left).toHaveLength(1);
    expect(button(CAL.button)).toHaveAttribute('aria-disabled', 'true');
    expect(box()).not.toBeDisabled();
    expect(runs()).toEqual([]);
  });

  it('send nothing when the person has left the chat meanwhile', async () => {
    let answer: (response: Response) => void = () => undefined;
    serve({ leave: () => new Promise((resolve) => (answer = resolve)) });
    const view = chat();
    await find(MAIL.title);
    fireEvent.click(button(MAIL.button));
    view.show({ threadId: 'other', mainChat: false });
    answer(new Response(null, { status: 204 }));
    await settle();
    expect(runs()).toEqual([]);
    expect(readUnsent('other')).toBe('');
  });

  it('Non ora removes its row only, without reading again or sending', async () => {
    const look = serve();
    chat();
    await find(MAIL.title);
    fireEvent.click(nth(1));
    await settle();
    expect(look.left).toEqual(['POST /api/proposals/b2/leave']);
    expect(screen.queryByText(CAL.title)).toBeNull();
    expect(screen.getByText(MAIL.title)).toBeInTheDocument();
    expect(screen.getByText(ODD.title)).toBeInTheDocument();
    expect(look.reads).toBe(1);
    expect(runs()).toEqual([]);
  });

  it('hand the keyboard focus to the next row, then to the message box', async () => {
    serve();
    chat();
    await find(MAIL.title);
    press(nth(1));
    await settle();
    expect(nth(1)).toHaveFocus();
    expect(nth(1)).toHaveAccessibleDescription(ODD.title);
    press(nth(1));
    await settle();
    expect(nth(0)).toHaveFocus();
    press(nth(0));
    await settle();
    expect(box()).toHaveFocus();
  });

  it('give the message box the focus after a start by keyboard', async () => {
    serve();
    chat();
    await find(MAIL.title);
    press(button(MAIL.button));
    await settle();
    expect(box()).toHaveFocus();
  });

  it('leave the focus where the person took it meanwhile', async () => {
    let answer: (response: Response) => void = () => undefined;
    serve({ leave: () => new Promise((resolve) => (answer = resolve)) });
    chat();
    await find(MAIL.title);
    press(nth(0));
    box().focus();
    answer(new Response(null, { status: 204 }));
    await settle();
    expect(screen.queryByText(MAIL.title)).toBeNull();
    expect(box()).toHaveFocus();
  });

  it('ignore the second half of a double tap, which lands on the row that moved up', async () => {
    const look = serve();
    chat();
    await find(MAIL.title);
    fireEvent.click(nth(0), { detail: 1 });
    await settle();
    fireEvent.click(nth(0), { detail: 2 });
    await settle();
    expect(look.left).toEqual(['POST /api/proposals/a1/leave']);
  });
});
