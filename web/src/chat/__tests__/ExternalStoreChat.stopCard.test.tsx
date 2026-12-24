import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { act, fireEvent, screen, waitFor, within } from '@testing-library/react';
import i18n from '../../i18n/i18n';
import { mail } from '../../approvals/__tests__/approvalCardHarness';
import type { Approval } from '../../approvals/useApprovals';
import { ExternalStoreChat } from '../ExternalStoreChat';
import { historyResponse, renderChat } from './approvalChatHarness';
import { sseBody } from './chatTestHarness';
import {
  asked,
  deferred,
  press,
  refused,
  serve,
  settle,
  stopButton,
  STOP,
  STOPPED,
  stopped,
} from './stopChatHarness';

// What the page says of a message once Stop was pressed on it, and once the run that sends it is
// cut: "Inviata" is only for one that nobody held.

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
      expect(region()).toBe('Inviata');
    });
    fireEvent.click(await stopButton());
    expect(await cards.findByText('Annullata')).toBeInTheDocument();
    expect(screen.getByTestId('thread-approvals').textContent).not.toContain('Inviata');
    list.settle(undefined);
    await settle();
    expect(posted).not.toContain('/agent/run');
  });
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

  it.each([
    ['read', () => historyResponse([asked])],
    ['not read', refused(500)],
  ])('before any call, the history %s: still offers to try again', async (_name, after) => {
    await cut({ run: cutAfter([]), after });
    expect(await screen.findByText(/prima di rimandare l’ultimo messaggio/)).toBeInTheDocument();
  });
});
