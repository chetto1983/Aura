import { act, fireEvent, render, screen, waitFor } from '@testing-library/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import i18n from '../../i18n/i18n';
import { APPROVALS_KEY, type Approval } from '../../approvals/useApprovals';
import { ExternalStoreChat } from '../ExternalStoreChat';
import { readUnsent } from '../unsentText';
import { THREAD_ATTRIBUTE } from '../useHeldCard';
import { row } from './approvalChatHarness';
import { layOut, PX, putLayoutBack } from './threadLayout';
import { jsonResponse, sendPrompt, sseResponse, withTurnSeqs } from './chatTestHarness';

// The main chat (spec 2026-12-27, 1.6 and 1.7): read from its end, the rest on the way up, and one
// line whatever the device. The server below holds the turns and cuts them as the real one does.

interface Turn {
  readonly seq: number;
  readonly role: 'user' | 'assistant';
  readonly content: string;
}

const MAIN = 'main-1';
/** The server's part, small enough to draw many. */
const PART = 10;
let turns: Turn[];
/** What the page asked the history for, in order. */
let asked: string[];
/** Answers the next history reads in place of the server, in order. */
let answers: (() => Promise<Response>)[];
let live: string | undefined;
let approvals: Approval[];
let runs: (() => Promise<Response>)[];
let sent: { readonly url: string; readonly body: Record<string, unknown> }[];

const talk = (last: number) =>
  Array.from({ length: last }, (_, i): Turn => {
    const seq = i + 1;
    return { seq, role: seq % 2 === 1 ? 'user' : 'assistant', content: `turn ${String(seq)}` };
  });

function part(query: URLSearchParams) {
  const number = (name: string) => Number(query.get(name) ?? 0);
  const end = number('before') || turns.length + 1;
  const cut = number('from') || Math.max(1, end - Math.min(number('turns'), PART));
  const first = turns.findLast((t) => t.role === 'user' && t.seq <= cut)?.seq ?? 1;
  return jsonResponse({
    type: 'MESSAGES_SNAPSHOT',
    messages: turns
      .filter((t) => t.seq >= first && t.seq < end)
      .map((t) => ({
        id: `msg-${String(t.seq)}`,
        parentId: t.seq > first ? `msg-${String(t.seq - 1)}` : null,
        role: t.role,
        content: t.content,
        createdAt: '2026-12-27T09:00:00Z',
      })),
    firstSeq: turns.length === 0 ? 0 : first,
    earlier: turns.length > 0 && first > 1,
  });
}

function server(url: string, init?: RequestInit): Promise<Response> {
  const { pathname, searchParams, search } = new URL(url, 'http://x');
  if (pathname === `/threads/${MAIN}/messages` || pathname === '/threads/other/messages') {
    asked.push(search);
    return answers.shift()?.() ?? Promise.resolve(part(searchParams));
  }
  // No run outlives its server.
  if (pathname.startsWith('/agent/runs/') && init?.method !== 'POST')
    return Promise.resolve(new Response('', { status: 404 }));
  if (pathname === '/api/approvals') return Promise.resolve(jsonResponse(approvals));
  if (init?.method === 'POST') {
    const body = typeof init.body === 'string' ? (JSON.parse(init.body) as object) : {};
    sent.push({ url: pathname, body: { ...body } });
    if (pathname === '/agent/run') {
      return runs.shift()?.() ?? Promise.resolve(new Response('busy', { status: 409 }));
    }
    if (pathname.endsWith('/steer')) {
      const text = 'text' in body && typeof body.text === 'string' ? body.text : '';
      turns = [...turns, { seq: turns.length + 1, role: 'user', content: text }];
    }
    return Promise.resolve(new Response('{}', { status: 202 }));
  }
  if (/^\/api\/conversations\/[^/]+$/.test(pathname)) {
    return Promise.resolve(
      jsonResponse({
        ID: pathname.split('/').at(-1),
        TitleSet: true,
        ...(turns.length > 0 ? { last_seq: turns.length } : {}),
        ...(live !== undefined ? { live_run_id: live } : {}),
      }),
    );
  }
  return Promise.resolve(jsonResponse([]));
}

function answering(text: string, head: number, leaf: number) {
  return () =>
    Promise.resolve(
      sseResponse(
        withTurnSeqs(
          [
            { type: 'RUN_STARTED', threadId: MAIN, runId: 'run-1' },
            { type: 'TEXT_MESSAGE_START', messageId: 'live' },
            { type: 'TEXT_MESSAGE_CONTENT', messageId: 'live', delta: text },
            { type: 'TEXT_MESSAGE_END', messageId: 'live' },
            { type: 'RUN_FINISHED', threadId: MAIN, runId: 'run-1', outcome: { type: 'success' } },
          ],
          head,
          leaf,
        ),
      ),
    );
}

function held(give = () => Promise.resolve(new Response('', { status: 500 }))) {
  let let_go: (value: Promise<Response>) => void = () => undefined;
  const answer = new Promise<Response>((resolve) => {
    let_go = resolve;
  });
  return {
    answer: () => answer,
    give: (with_ = give) => {
      let_go(with_());
    },
  };
}

type Props = Partial<React.ComponentProps<typeof ExternalStoreChat>>;
const DEFAULTS: Props = { mainChat: true };

function open(props: Props = DEFAULTS) {
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false, refetchOnWindowFocus: false } },
  });
  const chat = (now: Props) => (
    <QueryClientProvider client={client}>
      <ExternalStoreChat threadId={MAIN} {...now} />
    </QueryClientProvider>
  );
  const view = render(chat(props));
  return {
    client,
    show: (now: Props) => {
      view.rerender(chat(now));
    },
  };
}

const drawn = () =>
  [...document.querySelectorAll<HTMLElement>('[data-message-id]')].map(
    (element) => /turn \d+|Hello from the (phone|computer)/.exec(element.textContent)?.[0] ?? '',
  );
const thread = () => {
  const viewport = document.querySelector<HTMLElement>(`[${THREAD_ATTRIBUTE}]`);
  if (viewport === null) throw new Error('no thread');
  return viewport;
};
function scrollTo(top: number) {
  thread().scrollTop = top;
  fireEvent.scroll(thread());
}
const action = (key: string) => screen.queryAllByRole('button', { name: i18n.t(key) });
const settle = (ms = 50) => act(() => new Promise((resolve) => setTimeout(resolve, ms)));

beforeEach(() => {
  turns = talk(40);
  asked = [];
  answers = [];
  live = undefined;
  approvals = [];
  runs = [];
  sent = [];
  vi.stubGlobal('fetch', vi.fn(server));
  layOut();
});

afterEach(() => {
  vi.restoreAllMocks();
  vi.unstubAllGlobals();
  putLayoutBack();
  localStorage.clear();
});

describe('the main chat, in parts', () => {
  it('opens on its end, and brings the part before when the reader goes up', async () => {
    open();
    await screen.findByText('turn 40');
    await settle();
    expect(asked).toEqual(['?turns=60']);
    expect(drawn()[0]).toBe('turn 31');

    expect(thread().scrollTop).toBe(PART * PX - 600);
    scrollTo(1000);
    await settle();
    expect(asked).toHaveLength(1);
    scrollTo(130);
    const under = () => screen.getByText('turn 33').closest('[data-message-id]');
    const before = under()?.getBoundingClientRect().top;
    await screen.findByText('turn 21');
    await settle();
    expect(under()?.getBoundingClientRect().top).toBe(before);
    expect(asked).toEqual(['?turns=60', '?before=31&turns=60']);
    expect(drawn()).toEqual(
      talk(40)
        .slice(20)
        .map((t) => t.content),
    );
  });

  it('asks once when the reader reaches the top twice', async () => {
    const wait = held(() => Promise.resolve(part(new URLSearchParams('before=31&turns=60'))));
    open();
    await screen.findByText('turn 40');
    await settle();
    answers = [wait.answer];
    scrollTo(100);
    scrollTo(0);
    scrollTo(50);
    expect(await screen.findByText(i18n.t('chat.earlier.loading'))).toBeTruthy();
    scrollTo(0);
    expect(asked).toHaveLength(2);
    await act(async () => {
      wait.give();
      await Promise.resolve();
    });
    await screen.findByText('turn 21');
    expect(screen.queryByText(i18n.t('chat.earlier.loading'))).toBeNull();
    expect(asked).toHaveLength(2);
  });

  it('goes up to the first message and then asks no more', async () => {
    turns = talk(20);
    open();
    await screen.findByText('turn 20');
    await settle();
    scrollTo(0);
    await screen.findByText('turn 1');
    await settle();
    scrollTo(0);
    await settle();
    expect(asked).toEqual(['?turns=60', '?before=11&turns=60']);
    expect(drawn()).toEqual(talk(20).map((t) => t.content));
  });

  it('offers to try again when the part did not come, and does not try by itself', async () => {
    open();
    await screen.findByText('turn 40');
    await settle();
    answers = [() => Promise.resolve(new Response('', { status: 500 }))];
    scrollTo(0);
    const again = await screen.findByRole('button', { name: i18n.t('chat.earlier.retry') });
    scrollTo(10);
    await settle();
    expect(asked).toHaveLength(2);
    fireEvent.click(again);
    await screen.findByText('turn 21');
    expect(screen.queryByRole('button', { name: i18n.t('chat.earlier.retry') })).toBeNull();
  });

  it('leaves a running answer as it is', async () => {
    open();
    await screen.findByText('turn 40');
    await settle();
    const frames = [
      { type: 'RUN_STARTED', threadId: MAIN, runId: 'run-1' },
      { type: 'STATE_DELTA', delta: [{ op: 'add', path: '/head_seq', value: 41 }] },
      { type: 'TEXT_MESSAGE_START', messageId: 'live' },
    ];
    let more: (frame: object) => void = () => undefined;
    let end: () => void = () => undefined;
    const encoder = new TextEncoder();
    const line = (frame: object) =>
      encoder.encode(`data: ${JSON.stringify(frame)}\n\n`) as Uint8Array;
    runs = [
      () =>
        Promise.resolve(
          new Response(
            new ReadableStream<Uint8Array>({
              start(controller) {
                for (const frame of frames) controller.enqueue(line(frame));
                more = (frame) => {
                  controller.enqueue(line(frame));
                };
                end = () => {
                  controller.close();
                };
              },
            }),
            { status: 200, headers: { 'Content-Type': 'text/event-stream' } },
          ),
        ),
    ];
    sendPrompt('turn 41');
    await settle();
    await act(async () => {
      more({ type: 'TEXT_MESSAGE_CONTENT', messageId: 'live', delta: 'turn 4' });
      await Promise.resolve();
    });
    scrollTo(0);
    await screen.findByText('turn 21');
    await act(async () => {
      more({ type: 'TEXT_MESSAGE_CONTENT', messageId: 'live', delta: '2' });
      more({ type: 'TEXT_MESSAGE_END', messageId: 'live' });
      more({ type: 'RUN_FINISHED', threadId: MAIN, runId: 'run-1', outcome: { type: 'success' } });
      end();
      await Promise.resolve();
    });
    await screen.findByText('turn 42');
    expect(drawn()).toEqual(
      talk(42)
        .slice(20)
        .map((t) => t.content),
    );
  });

  it('shows what was stored when Aura restarts under an answer', async () => {
    const cut = 'id: 1\ndata: {"type":"RUN_STARTED","threadId":"main-1","runId":"run-1"}\n\n';
    runs = [
      () => {
        turns = talk(42);
        return Promise.resolve(new Response(cut));
      },
    ];
    open();
    await screen.findByText('turn 40');
    sendPrompt('turn 41');
    await screen.findByText('turn 42', {}, { timeout: 4000 });
    expect(asked.at(-1)).toBe('?from=31');
  });

  it('opens a search hit from last month on its message', async () => {
    const marked = () => document.querySelector('[data-search-hit]')?.textContent;
    open({ mainChat: true, openAt: { threadId: MAIN, seq: 5, nonce: 1 } });
    await waitFor(() => {
      expect(marked()).toContain('turn 5');
    });
    expect(asked.slice(0, 2)).toEqual(['?turns=60', '?from=5']);
    await screen.findByText('turn 1');
    expect(drawn()).toEqual(talk(40).map((t) => t.content));
    const hit = document.querySelector('[data-search-hit]')?.getBoundingClientRect().top;
    expect(hit).toBe(0);
  });

  it('reads again from the first turn it shows, once a run is over', async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true });
    try {
      open();
      await screen.findByText('turn 40');
      await act(() => vi.advanceTimersByTimeAsync(100));
      scrollTo(0);
      await screen.findByText('turn 21');
      runs = [answering('turn 42', 41, 42)];
      sendPrompt('turn 41');
      await screen.findByText('turn 42');
      turns = talk(42);
      await act(() => vi.advanceTimersByTimeAsync(21_000));
      expect(asked.at(-1)).toBe('?from=21');
      expect(drawn()).toEqual(
        talk(42)
          .slice(20)
          .map((t) => t.content),
      );
    } finally {
      vi.useRealTimers();
    }
  });

  it('begins with nothing, and keeps all it holds from its first turn on', async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true });
    try {
      turns = [];
      runs = [answering('turn 2', 1, 2)];
      open();
      await screen.findByRole('heading', { name: i18n.t('chat.empty.thread.heading') });
      sendPrompt('turn 1');
      await screen.findByText('turn 2');
      turns = talk(2);
      await act(() => vi.advanceTimersByTimeAsync(21_000));
      expect(asked).toEqual(['?turns=60', '?from=1']);
      expect(drawn()).toEqual(['turn 1', 'turn 2']);
    } finally {
      vi.useRealTimers();
    }
  });

  it('takes the part in while a card is answered on the other device', async () => {
    approvals = [{ ...row('t-1', 'Send it?'), conversation_id: MAIN }];
    const { client } = open();
    await screen.findByText('Send it?');
    const wait = held(() => Promise.resolve(part(new URLSearchParams('before=31&turns=60'))));
    answers = [wait.answer];
    scrollTo(0);
    await screen.findByText(i18n.t('chat.earlier.loading'));
    approvals = [];
    await act(() => client.invalidateQueries({ queryKey: [APPROVALS_KEY] }));
    await waitFor(() => {
      expect(screen.queryByText('Send it?')).toBeNull();
    });
    wait.give();
    await screen.findByText('turn 21');
    expect(drawn()).toEqual(
      talk(40)
        .slice(20)
        .map((t) => t.content),
    );
  });

  it('fills the page when its end is a few lines', async () => {
    answers = [() => Promise.resolve(part(new URLSearchParams('turns=1')))];
    open();
    await screen.findByText('turn 29');
    expect(asked).toEqual(['?turns=60', '?before=39&turns=60']);
  });

  it('waits to be told which chat it is, and then reads it once', async () => {
    const view = open({ mainChat: 'unknown' });
    await settle();
    expect(asked).toEqual([]);
    expect(screen.getAllByText(i18n.t('conversations.loading'))).toHaveLength(1);
    view.show({ mainChat: true });
    await screen.findByText('turn 40');
    expect(asked).toEqual(['?turns=60']);
  });

  it('reads another chat whole', async () => {
    open({ threadId: 'other', mainChat: false });
    await screen.findByText('turn 1');
    scrollTo(0);
    await settle();
    expect(asked).toEqual(['?from=1']);
  });
});

describe('the main chat, on two devices', () => {
  it('shows one line after both have written from the same screen', async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true });
    try {
      turns = talk(2);
      // This page has not seen turns 3 and 4, which the phone wrote.
      const stale = part(new URLSearchParams('turns=60'));
      answers = [() => Promise.resolve(stale)];
      turns = [
        ...turns,
        { seq: 3, role: 'user', content: 'Hello from the phone' },
        { seq: 4, role: 'assistant', content: 'turn 4' },
      ];
      runs = [
        () => {
          turns = [
            ...turns,
            { seq: 5, role: 'user', content: 'Hello from the computer' },
            { seq: 6, role: 'assistant', content: 'turn 6' },
          ];
          return answering('turn 6', 5, 6)();
        },
      ];
      open();
      await screen.findByText('turn 2');
      sendPrompt('Hello from the computer');
      await screen.findByText('turn 6');
      await act(() => vi.advanceTimersByTimeAsync(41_000));
      expect(drawn()).toEqual([
        'turn 1',
        'turn 2',
        'Hello from the phone',
        'turn 4',
        'Hello from the computer',
        'turn 6',
      ]);
      expect(screen.queryByText(/\d \/ \d/)).toBeNull();
    } finally {
      vi.useRealTimers();
    }
  });

  it('draws branches stored before the rule as one line', async () => {
    answers = [
      () =>
        Promise.resolve(
          jsonResponse({
            type: 'MESSAGES_SNAPSHOT',
            messages: [
              { id: 'msg-1', parentId: null, role: 'user', content: 'turn 1' },
              { id: 'msg-2', parentId: 'msg-1', role: 'assistant', content: 'turn 2' },
              { id: 'msg-3', parentId: 'msg-1', role: 'assistant', content: 'turn 3' },
              { id: 'msg-4', parentId: 'msg-2', role: 'user', content: 'turn 4' },
            ],
            firstSeq: 1,
            earlier: false,
          }),
        ),
    ];
    open();
    await screen.findByText('turn 4');
    expect(drawn()).toEqual(['turn 1', 'turn 2', 'turn 3', 'turn 4']);
  });

  it('gives a message sent while the other device waits for its answer to that run', async () => {
    turns = talk(2);
    open();
    await screen.findByText('turn 2');
    await settle();
    live = 'run-of-the-phone';
    sendPrompt('Hello from the computer');
    await waitFor(() => {
      expect(sent.at(-1)).toEqual({
        url: '/agent/runs/run-of-the-phone/steer',
        body: { text: 'Hello from the computer' },
      });
    });
    await settle();
    expect(screen.getAllByText('Hello from the computer')).toHaveLength(1);
    expect(screen.queryByText('busy')).toBeNull();
    expect(screen.getByPlaceholderText<HTMLTextAreaElement>('Ask Aura').value).toBe('');
  });

  it('sends the message as its own turn when that run has just ended', async () => {
    turns = talk(2);
    runs = [
      () => Promise.resolve(new Response('busy', { status: 409 })),
      answering('turn 4', 3, 4),
    ];
    open();
    await screen.findByText('turn 2');
    await settle();
    sendPrompt('turn 3');
    await screen.findByText('turn 4', {}, { timeout: 4000 });
    expect(sent.filter(({ url }) => url === '/agent/run')).toHaveLength(2);
    expect(drawn()).toEqual(['turn 1', 'turn 2', 'turn 3', 'turn 4']);
  });

  it('gives the text back when the chat stays busy', async () => {
    turns = talk(2);
    open();
    await screen.findByText('turn 2');
    await settle();
    sendPrompt('turn 3');
    await waitFor(
      () => {
        expect(readUnsent(MAIN)).toBe('turn 3');
      },
      { timeout: 6000 },
    );
  }, 10_000);
});

describe('what a message of the main chat offers', () => {
  it('has neither an edit nor another answer, and keeps copy', async () => {
    turns = talk(4);
    open();
    await screen.findByText('turn 4');
    expect(action('chat.action.edit')).toHaveLength(0);
    expect(action('chat.action.reload')).toHaveLength(0);
    expect(action('chat.action.copy')).toHaveLength(4);
  });

  it('has them in any other chat', async () => {
    turns = talk(4);
    open({ threadId: 'other', mainChat: false });
    await screen.findByText('turn 4');
    expect(action('chat.action.edit')).toHaveLength(2);
    expect(action('chat.action.reload')).toHaveLength(2);
  });
});
