import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { act, fireEvent, screen, waitFor, within } from '@testing-library/react';
import i18n from '../../i18n/i18n';
import { mail } from '../../approvals/__tests__/approvalCardHarness';
import type { Approval } from '../../approvals/useApprovals';
import { ExternalStoreChat } from '../ExternalStoreChat';
import { historyResponse, renderChat } from './approvalChatHarness';
import { jsonResponse, sseBody } from './chatTestHarness';
import {
  asked,
  deferred,
  openRun,
  press,
  refused,
  serve,
  settle,
  stopButton,
  STOP,
  STOPPED,
  stopName,
  stopped,
} from './stopChatHarness';

// What the page says of a message once Stop was pressed on it, and once the run that sends it is
// cut. It is never called sent: whether it left is for the answer that follows to say.

const here = (token: string, subject: string, over: Partial<Approval> = {}): Approval => ({
  ...mail(token, subject),
  conversation_id: 'c-1',
  ...over,
});
const offer = here('m-1', 'Offerta');
const worker = here('w-1', 'Gita', { source: 'worker-1' });

/** Every text the thread's region has held, for a screen reader and as a receipt. */
function watchWords() {
  const heard = new Set<string>();
  const note = () => {
    const cards = screen.queryByTestId('thread-approvals');
    if (cards !== null) heard.add(cards.textContent);
  };
  const observer = new MutationObserver(note);
  observer.observe(document.body, { childList: true, subtree: true, characterData: true });
  note();
  return {
    all: () => [...heard].join('\n'),
    end: () => {
      observer.disconnect();
    },
  };
}

const region = () =>
  screen.getByTestId('thread-approvals').querySelector('p[role="status"]')?.textContent;

const open = async (script: Parameters<typeof serve>[0]) => {
  const reply = deferred<undefined>();
  const served = serve({ reply: () => reply.promise, ...script });
  renderChat(<ExternalStoreChat threadId="c-1" />);
  await screen.findByRole('form');
  const words = watchWords();
  return { ...served, reply, words };
};

beforeEach(async () => {
  await i18n.changeLanguage('it');
  vi.stubGlobal('CSS', { escape: (value: string) => value });
  vi.spyOn(console, 'error').mockImplementation(() => undefined);
});
afterEach(async () => {
  vi.unstubAllGlobals();
  vi.restoreAllMocks();
  await i18n.changeLanguage('en');
});

describe('a message that Stop has held', () => {
  it('alone in its card: is never called sent, and the region says that the run is over', async () => {
    const { reply, words, posted } = await open({ rows: [offer], unlisted: true });
    await press('button', 'Invia');
    fireEvent.click(await stopButton());
    reply.settle(undefined);
    await screen.findByText(STOPPED);
    await waitFor(() => {
      expect(region()).toBe('Esecuzione annullata.');
    });
    await settle();
    words.end();
    expect(posted.at(-1)).toBe(STOP);
    expect(words.all()).not.toContain('Inviata');
  });

  it('beside a background worker’s card still open: its line reads cancelled', async () => {
    const { reply, words } = await open({ rows: [offer, worker], outcome: 'continue' });
    await press('button', 'Invia');
    fireEvent.click(await stopButton());
    reply.settle(undefined);
    await screen.findByText(STOPPED);
    const cards = within(screen.getByTestId('thread-approvals'));
    expect(await cards.findByText('Annullata')).toBeInTheDocument();
    await settle();
    words.end();
    expect(words.all()).not.toContain('Inviata');
    expect(cards.getByRole('button', { name: 'Invia' })).toBeInTheDocument();
  });

  it('with the last of two cards: the one approved before is cancelled too', async () => {
    const second = here('m-2', 'Listino');
    const { posted, words } = await open({
      rows: [offer, second],
      reply: () => (posted.length > 2 ? last.promise : Promise.resolve()),
      unlisted: true,
    });
    const last = deferred<undefined>();
    await press('button', 'Invia');
    await screen.findByText('1 di 2');
    await press('button', 'Invia');
    fireEvent.click(await stopButton());
    last.settle(undefined);
    await screen.findByText(STOPPED);
    await waitFor(() => {
      expect(within(screen.getByTestId('thread-approvals')).getAllByText('Annullata')).toHaveLength(
        2,
      );
    });
    words.end();
    expect(words.all()).not.toContain('Inviata');
  });

  it('pressed after the reply and before the run: what was said is taken back', async () => {
    const { posted } = await open({
      rows: [offer, worker],
      outcome: 'continue',
      reply: () => Promise.resolve(),
      unlisted: false,
    });
    const list = deferred<undefined>();
    const server = fetch;
    vi.stubGlobal('fetch', async (input: string, init?: RequestInit) => {
      if (input === '/api/approvals' && posted.includes('replied')) await list.promise;
      return server(input, init);
    });
    await press('button', 'Invia');
    const cards = within(screen.getByTestId('thread-approvals'));
    await waitFor(() => {
      expect(region()).toBe('Approvata');
    });
    fireEvent.click(await stopButton());
    expect(await cards.findByText('Annullata')).toBeInTheDocument();
    expect(screen.getByTestId('thread-approvals').textContent).not.toContain('Approvata');
    list.settle(undefined);
    await settle();
    expect(posted).not.toContain('/agent/run');
  });
});

// A worker's card keeps the shared card on screen after the turn's own two are decided.
describe('a message approved while another card waited', () => {
  const second = here('m-2', 'Listino');
  const lastOfTwo = (answers: number) => (answers === 1 ? 'pending' : 'continue');
  const cards = () => within(screen.getByTestId('thread-approvals'));
  /** On the lines: the region for a screen reader is a paragraph. */
  const reading = (word: string) => cards().queryAllByText(word, { selector: 'span' });
  const both = async (script: Parameters<typeof serve>[0], answerSecond: string, of = 3) => {
    const last = deferred<undefined>();
    const later = deferred<undefined>();
    let answers = 0;
    const served = await open({
      rows: [offer, second, worker],
      outcome: lastOfTwo,
      reply: () => {
        answers += 1;
        if (answers === 1) return Promise.resolve();
        return answers === 2 ? last.promise : later.promise;
      },
      ...script,
    });
    await press('button', 'Invia');
    await screen.findByText(`1 di ${String(of)}`);
    await press('button', answerSecond);
    return { ...served, last, later };
  };

  it('is cancelled when the other is declined and Stop comes before that reply', async () => {
    const { last, words, posted } = await both({}, 'Non inviare');
    fireEvent.click(await stopButton());
    last.settle(undefined);
    await screen.findByText(STOPPED);
    expect(await cards().findByText('Annullata')).toBeInTheDocument();
    expect(cards().getByText('Non inviata')).toBeInTheDocument();
    await settle();
    words.end();
    expect(words.all()).not.toContain('Inviata');
    expect(posted).not.toContain('/agent/run');
  });

  it('is cancelled with the other when Stop comes after the replies and before the run', async () => {
    const { last, posted } = await both({}, 'Invia');
    const list = deferred<undefined>();
    const server = fetch;
    vi.stubGlobal('fetch', async (input: string, init?: RequestInit) => {
      if (input === '/api/approvals') await list.promise;
      return server(input, init);
    });
    last.settle(undefined);
    await screen.findByText('2 di 3');
    fireEvent.click(await stopButton());
    await waitFor(() => {
      expect(reading('Annullata')).toHaveLength(2);
    });
    expect(cards().queryByText('Approvata')).toBeNull();
    list.settle(undefined);
    await settle();
    expect(posted).not.toContain('/agent/run');
  });

  it('is only approved when Stop comes with their run on: it may have left', async () => {
    const { last, posted } = await both({ run: openRun }, 'Invia');
    last.settle(undefined);
    await waitFor(() => {
      expect(posted).toContain('/agent/run');
      expect(reading('Approvata')).toHaveLength(2);
    });
    fireEvent.click(await stopButton());
    await screen.findByText(STOPPED);
    expect(reading('Approvata')).toHaveLength(2);
    expect(cards().queryByText('Annullata')).toBeNull();
  });

  it('stays approved when a later message is stopped', async () => {
    const third = here('m-3', 'Fattura');
    const { last, later, posted } = await both(
      { rows: [offer, second, third, worker] },
      'Invia',
      4,
    );
    last.settle(undefined);
    await waitFor(() => {
      expect(posted).toContain('/agent/run');
    });
    await settle();
    expect(reading('Approvata')).toHaveLength(2);
    await press('button', 'Invia');
    fireEvent.click(await stopButton());
    later.settle(undefined);
    await screen.findByText(STOPPED);
    expect(reading('Annullata')).toHaveLength(1);
    expect(reading('Approvata')).toHaveLength(2);
  });
});

// The other card was answered on another device: the turn goes on there.
it('a held message is only approved once no card of its turn waits: it may have left', async () => {
  const reply = deferred<undefined>();
  let answers = 0;
  const { posted } = await open({
    rows: [offer, here('m-2', 'Listino'), worker],
    outcome: (count) => (count === 1 ? 'pending' : 'approved'),
    reply: () => {
      answers += 1;
      return answers === 1 ? Promise.resolve() : reply.promise;
    },
  });
  const cards = within(screen.getByTestId('thread-approvals'));
  await press('button', 'Invia');
  await screen.findByText('1 di 3');
  await stopButton();
  const server = fetch;
  vi.stubGlobal('fetch', (input: string, init?: RequestInit) =>
    input === '/api/approvals' ? Promise.resolve(jsonResponse([worker])) : server(input, init),
  );
  window.dispatchEvent(new Event('visibilitychange'));
  await screen.findByText('2 di 3');
  expect(cards.getByText('Approvata', { selector: 'span' })).toBeInTheDocument();
  // Nothing is left here for a Stop to hold.
  expect(screen.queryByRole('button', { name: stopName() })).toBeNull();

  fireEvent.click(cards.getByRole('button', { name: /Gita/ }));
  await press('button', 'Invia');
  fireEvent.click(await stopButton());
  reply.settle(undefined);
  await screen.findByText(STOPPED);
  await settle();
  expect(posted.at(-1)).toBe(STOP);
  expect(cards.queryByText('Annullata')).toBeNull();
  expect(cards.queryByText(i18n.t('approval.message.held'))).toBeNull();
});

describe('a message whose Stop the server refused', () => {
  it('reads approved: neither sent nor cancelled, and not either after another Stop', async () => {
    const { reply, words, stopRequests } = await open({
      rows: [offer, worker],
      outcome: 'continue',
      stops: [refused(409), refused(409), stopped],
    });
    await press('button', 'Invia');
    fireEvent.click(await stopButton());
    reply.settle(undefined);
    const again = await screen.findByRole('button', { name: 'Ferma di nuovo' }, { timeout: 4000 });
    const cards = within(screen.getByTestId('thread-approvals'));
    expect(cards.getByText('Approvata')).toBeInTheDocument();
    expect(cards.queryByText('Annullata')).toBeNull();

    // The run that held the conversation can have sent it meanwhile.
    fireEvent.click(again);
    await waitFor(() => {
      expect(stopRequests).toHaveLength(3);
    });
    await settle();
    words.end();
    expect(cards.getByText('Approvata')).toBeInTheDocument();
    expect(words.all()).not.toContain('Inviata');
    expect(words.all()).not.toContain('Esecuzione annullata.');
  });
});

describe('a run that goes on from an answer and is cut', () => {
  const CALL = [
    { type: 'TOOL_CALL_START', toolCallId: 'm-1', toolCallName: 'mail__send_message' },
    { type: 'TOOL_CALL_END', toolCallId: 'm-1' },
  ];
  const RESULT = { type: 'TOOL_CALL_RESULT', toolCallId: 'm-1', messageId: 't', content: 'sent' };
  const cutAfter = (frames: readonly Record<string, unknown>[]) => () => {
    const started = { type: 'RUN_STARTED', threadId: 'c-1', runId: 'run-7' };
    let sent = false;
    const body = new ReadableStream<Uint8Array>({
      pull(controller) {
        if (sent) {
          controller.error(new TypeError('network error'));
          return;
        }
        sent = true;
        controller.enqueue(new TextEncoder().encode(sseBody([started, ...frames])));
      },
    });
    return new Response(body, { headers: { 'Content-Type': 'text/event-stream' } });
  };
  const RESEND = /riprova|rimanda/i;
  const cut = async (script: Parameters<typeof serve>[0]) => {
    const { posted } = await open({
      rows: [offer],
      reply: () => Promise.resolve(),
      ...script,
    });
    await press('button', 'Invia');
    await waitFor(() => {
      expect(posted).toContain('/agent/run');
    });
    await act(() => settle(150));
  };

  it('after a call ran: the history takes its place', async () => {
    const saved = [asked, { id: 'msg-2', role: 'assistant', content: 'La mail è partita.' }];
    await cut({ run: cutAfter([...CALL, RESULT]), after: () => historyResponse(saved) });
    expect(await screen.findByText('La mail è partita.')).toBeInTheDocument();
    expect(document.body.textContent).not.toMatch(RESEND);
    expect(screen.queryByText(/Connessione persa/)).toBeNull();
  });

  it.each([
    ['ran', [...CALL, RESULT]],
    ['had begun', CALL],
  ])('after a call %s, with no history to read: does not ask to send again', async (_n, frames) => {
    await cut({ run: cutAfter(frames), after: refused(500) });
    expect(await screen.findByText(/Connessione persa/)).toBeInTheDocument();
    expect(screen.getByText(/i passi qui sopra mostrano/)).toBeInTheDocument();
    expect(document.body.textContent).not.toMatch(RESEND);
  });

  // Aura often says what she is about to do in the turn that waits: that is no answer yet.
  const waiting = {
    id: 'msg-2',
    role: 'assistant',
    content: 'Preparo la mail.',
    toolCalls: [{ id: 'm-1', type: 'function', function: { name: 'mail__send_message' } }],
  };
  it.each([
    ['read', () => historyResponse([asked])],
    ['read, with words before the call', () => historyResponse([asked, waiting])],
    ['not read', refused(500)],
  ])('before any call, the history %s: still offers to try again', async (_name, after) => {
    await cut({ run: cutAfter([]), after });
    expect(await screen.findByText(/prima di rimandare l’ultimo messaggio/)).toBeInTheDocument();
  });
});
