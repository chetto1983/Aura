import { act, fireEvent, screen } from '@testing-library/react';
import { focusManager, onlineManager } from '@tanstack/react-query';
import { afterEach, beforeEach, vi } from 'vitest';
import i18n from '../../../i18n/i18n';
import { answering, open, reset, server, settle, talk } from '../../__tests__/mainChatHarness';
import { layOut, putLayoutBack } from '../../__tests__/threadLayout';

// The main chat's server with what Aura would start from, under its last message
// (spec 2026-12-27-main-chat-and-call-design.md, 1.4).

export const MAIL = {
  id: 'a1',
  icon: 'mail',
  title: 'Posso rispondere a Mario Rossi',
  reason: 'Giovedì ti ha chiesto il prezzo dei ricambi.',
  button: 'Prepara la risposta',
};
export const MAIL_TURN =
  '«Posso rispondere a Mario Rossi»\nGiovedì ti ha chiesto il prezzo dei ricambi.\n\nPrepara la risposta';
export const CAL = {
  id: 'b2',
  icon: 'calendar',
  title: 'Posso prepararti per le 15:00',
  reason: 'Vedi Officine Verdi.',
  button: 'Fammi il punto',
};
export const ODD = { ...CAL, id: 'c3', icon: 'volcano', title: 'Finiamo?', button: 'Cominciamo' };

// The harness stores its turns at 9:00; the look ran after them, and the person's clock is later.
export const LOOKED = '2026-12-27T12:00:00Z';
export const NEXT_LOOK = '2026-12-27T17:00:00Z';
const NOW = new Date('2026-12-27T15:00:00Z');

export const json = (body: unknown, status = 200) =>
  new Response(JSON.stringify(body), { status, headers: { 'Content-Type': 'application/json' } });
export const never = () => new Promise<Response>(() => undefined);

interface Served {
  read?: () => Promise<Response>;
  leave?: () => Promise<Response>;
}

export const offered =
  (items: readonly object[], lookedAt = LOOKED) =>
  () =>
    Promise.resolve(json({ items, lookedAt }));

/** The harness's server, with the offers. `look.read` is what the next read answers. */
export function serve({ read, leave }: Served = {}) {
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

export function chat(props: Parameters<typeof open>[0] = { mainChat: true }) {
  const draft = vi.fn();
  return { ...open({ ...props, onRequestDraftPrompt: draft }), draft };
}

export function at<T>(list: readonly T[], index: number): T {
  const found = list[index];
  if (found === undefined) throw new Error(`nothing at ${String(index)}`);
  return found;
}
export const button = (name: string) => screen.getByRole('button', { name });
export const find = (text: string) => screen.findByText(text);
export const notNow = () => screen.queryAllByRole('button', { name: 'Non ora' });
export const nth = (index: number) => at(notNow(), index);
export const list = () => screen.queryByRole('list', { name: 'Suggerimenti' });
export const starters = () => screen.queryByRole('button', { name: 'Cerca un argomento' });
export const failure = () =>
  screen.queryByText('Non è stato possibile completare la richiesta. Riprova.');
export const fold = () => screen.queryByRole('button', { name: /propost[ae] per oggi/ });
export const box = () => screen.getByRole<HTMLTextAreaElement>('textbox');
export const runs = () => server.sent.filter(({ url }) => url === '/agent/run');
export const sentWords = () =>
  runs().map(({ body }) => (body.messages as { content: string }[]).at(-1)?.content);
/** A press of Enter on it: the focus is there, and the click counts no pointer. */
export function press(target: HTMLElement) {
  target.focus();
  fireEvent.click(target);
}
/** The person leaves the page and comes back to it. */
export async function comeBack() {
  act(() => {
    focusManager.setFocused(false);
    focusManager.setFocused(true);
  });
  await settle();
}

/** Called at the top of each suite of the offers. */
export function setUpOffers() {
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
}
