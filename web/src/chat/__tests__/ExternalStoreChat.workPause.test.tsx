import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { act, fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import i18n from '../../i18n/i18n';
import type { Approval } from '../../approvals/useApprovals';
import { usePendingMessageDrafts } from '../../approvals/usePendingMessageDrafts';
import { ExternalStoreChat } from '../ExternalStoreChat';
import type { CoordinatorRunStatus } from '../workers/workerStream';
import { approvalsFetch, historyResponse, row } from './approvalChatHarness';
import { sendPrompt, sseBody } from './chatTestHarness';
import {
  asked,
  call,
  end,
  FINISHED,
  must,
  PAUSED,
  round,
  rows,
  say,
  start,
  type Made,
  withheld,
} from './workHarness';

// A turn's line through a pause, in the whole chat: what the person answers in this tab, after a
// reload or before the history came, and Stop. Unless a test gives `reads`, no history comes at a
// run's end or after an answer, as when those requests fail: the line has to be right without it.

type Raw = Record<string, unknown>;

function deferred() {
  let resolve: (response: Response) => void = () => undefined;
  const promise = new Promise<Response>((done) => {
    resolve = done;
  });
  return { promise, resolve };
}

beforeEach(async () => {
  await i18n.changeLanguage('en');
  vi.stubGlobal('CSS', { escape: (value: string) => value });
});

afterEach(() => {
  vi.unstubAllGlobals();
});

const approval = (id: string): Approval => ({
  ...row(`gate-${id}`, `Approve ${id}?`),
  kind: 'approval',
  tool_call_id: id,
});
/** ask_user names no call (internal/agui/approvals_api.go). */
const question = row('ask', 'Which one?');

function stream(frames: readonly object[], open = false): Response {
  const body = new ReadableStream<Uint8Array>({
    start(controller) {
      controller.enqueue(new TextEncoder().encode(sseBody(frames as Raw[])));
      if (!open) controller.close();
    },
  });
  return new Response(body, { status: 200, headers: { 'Content-Type': 'text/event-stream' } });
}

/** The run the workers' stream reports: what this file's chat is told. */
const watched = vi.hoisted(() => ({ coordinator: undefined as CoordinatorRunStatus | undefined }));
vi.mock('../workers/useWorkerStatuses', () => ({
  useWorkerStatuses: (conversationId: string) => ({
    conversationId,
    statuses: new Map(),
    ...(watched.coordinator === undefined ? {} : { coordinator: watched.coordinator }),
  }),
}));

const DRAFT = {
  id: 'd1',
  conversation_id: 'c-1',
  status: 'pending',
  arguments: { recipient: '1', message: 'hi' },
  expires_at: '2030-01-01T00:15:00Z',
  send_at: '2030-01-01T00:00:00Z',
};
const draftAnswer = (body: Raw) => new Response(JSON.stringify(body), { status: 200 });

const PendingDrafts = () => <>{usePendingMessageDrafts().data?.length}</>;

/** The chat of c-1 over a server with this history, these approvals and these runs in turn. */
function chat(options: {
  readonly history?: readonly Raw[];
  readonly pending?: readonly Approval[];
  readonly runs?: readonly (() => Response)[];
  /** The approvals are listed only from the first run's end. */
  readonly afterRun?: boolean;
  /** What each read of the history gets, in place of `history`; the last one repeats. */
  readonly reads?: readonly (() => Promise<Response>)[];
  /** One WhatsApp draft, and what its answer gets: by default another call still waits. */
  readonly draft?: Raw;
  readonly draftReply?: () => Promise<Response>;
  /** Shows the drafts of every thread too, as the Aura panel does, and holds back their read after
   *  the answer. */
  readonly draftReread?: Promise<unknown>;
}) {
  const { history = [], pending = [], runs = [], afterRun = false, reads = [], draft } = options;
  const server = approvalsFetch(
    pending,
    [],
    [{ id: 'msg-0', role: 'user', content: 'go' }, ...history],
  ) as unknown as typeof fetch;
  let listed = !afterRun;
  let ran = 0;
  let read = 0;
  const posted: string[] = [];
  const runBodies: string[] = [];
  vi.stubGlobal(
    'fetch',
    vi.fn((input: string, init?: RequestInit) => {
      if (init?.method === 'POST') posted.push(input);
      if (input === '/agent/run') runBodies.push(init?.body as string);
      const run = input === '/agent/run' ? runs[ran] : undefined;
      if (run !== undefined) {
        ran += 1;
        return Promise.resolve(run());
      }
      if (input === '/threads/c-1/messages?from=1' && reads.length > 0) {
        read += 1;
        return (reads[read - 1] ?? reads.at(-1))?.();
      }
      if (
        input === '/threads/c-1/messages?from=1' &&
        posted.some((url) => url.endsWith('/resolve'))
      )
        return Promise.reject(new TypeError('offline'));
      if (draft !== undefined && input.startsWith('/api/message-drafts')) {
        if (input.endsWith('/resolve'))
          return (
            options.draftReply?.() ??
            Promise.resolve(draftAnswer({ status: 'declined', outcome: 'pending', remaining: 1 }))
          );
        const answered = posted.some((url) => url.endsWith('/resolve'));
        const listedHere = !answered && !input.endsWith('=c-2');
        const listing = () => new Response(JSON.stringify(listedHere ? [draft] : []));
        return answered && options.draftReread !== undefined
          ? options.draftReread.then(listing)
          : Promise.resolve(listing());
      }
      if (input === '/api/approvals' && !listed)
        return Promise.resolve(new Response('[]', { status: 200 }));
      return server(input, init);
    }),
  );
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  const tree = (threadId: string, coordinator?: CoordinatorRunStatus) => {
    watched.coordinator = coordinator;
    return (
      <QueryClientProvider client={client}>
        {options.draftReread !== undefined ? <PendingDrafts /> : null}
        <ExternalStoreChat threadId={threadId} />
      </QueryClientProvider>
    );
  };
  const view = render(tree('c-1'));
  return {
    posted,
    runBodies,
    reads: () => read,
    /** What the worker stream says at a run's end, which refreshes the history. */
    finished: (run_id: string) => {
      view.rerender(tree('c-1', { run_id, status: 'finished' }));
    },
    show: (threadId: string) => {
      view.rerender(tree(threadId));
    },
    list: () => {
      listed = true;
      return act(() => client.invalidateQueries());
    },
  };
}

const lineOf = () => screen.getByTestId('work-line').querySelector('button')?.textContent;
const waiting = async () => {
  await waitFor(() => {
    expect(lineOf()).toBe('Paused · waiting for you');
  });
};
const becomes = async (text: string) => {
  await waitFor(() => {
    expect(lineOf()).toBe(text);
  });
};

/** Presses a control once it takes an answer: a line's do after its first 600 ms. */
async function press(role: string, name: string) {
  await waitFor(() => {
    expect(screen.getByRole<HTMLButtonElement>(role, { name }).disabled).toBe(false);
  });
  fireEvent.click(screen.getByRole(role, { name }));
}
function answerDraft(key: string) {
  const card = screen.getByText(i18n.t('messageDraft.whatsappTitle')).closest('section');
  fireEvent.click(within(must(card)).getByRole('button', { name: i18n.t(key) }));
}
async function accept() {
  await press('option', 'Yes');
  await press('button', 'Answer');
}

describe('after a reload while the thread waits', () => {
  it('approved: one step of the line, from waiting to done, and the line stays open', async () => {
    chat({
      history: round(1, [{ id: 'a' }, asked('b')]),
      pending: [approval('b')],
      runs: [() => stream([...start('b', 'board', 3000), ...end('b', 4000), FINISHED])],
    });
    await waiting();
    fireEvent.click(screen.getByRole('button', { name: /waiting for you/ }));
    await accept();
    await becomes('2 steps');
    expect(rows()).toHaveLength(2);
    expect(screen.getByRole('button', { name: '2 steps' }).getAttribute('aria-expanded')).toBe(
      'true',
    );
  });

  it('two calls answered in turn: waits until the last, then counts the refused one', async () => {
    chat({
      history: round(1, [{ id: 'a' }, asked('b'), asked('c')]),
      pending: [approval('b'), approval('c')],
      runs: [() => stream([...call('b', 'board', 3000, 4000), ...say('t', 'Done.'), FINISHED])],
    });
    await waiting();
    await accept();
    await screen.findByText('1 of 2');
    expect(lineOf()).toBe('Paused · waiting for you');
    await press('button', 'Decline');
    await becomes('3 steps · 1 refused');
  });

  it('refused: the run goes on and the line ends', async () => {
    chat({
      history: round(1, [{ id: 'a' }, asked('b')]),
      pending: [approval('b')],
      runs: [() => stream([...say('t', 'All right.'), FINISHED])],
    });
    await waiting();
    await press('button', 'Decline');
    await screen.findByText('All right.');
    expect(lineOf()).toBe('2 steps · 1 refused');
  });

  it('cancelled: no run follows, and the call reads as not run', async () => {
    const { posted } = chat({
      history: round(1, [{ id: 'a' }, asked('b')]),
      pending: [approval('b')],
    });
    await waiting();
    await press('button', 'Cancel run');
    await becomes('2 steps · 1 not run');
    expect(posted).not.toContain('/agent/run');
  });

  it.each([
    ['answered', accept, [() => stream([...say('t', 'Noted.'), FINISHED])], '2 steps'],
    ['cancelled', () => press('button', 'Cancel run'), [], '2 steps · 1 not run'],
  ])('a question %s leaves nothing waiting', async (_, act_, runs, ends) => {
    chat({
      history: round(1, [
        { id: 'a' },
        { id: 'q', name: 'ask_user', marks: { awaitingInput: true }, result: null },
      ]),
      pending: [question],
      runs,
    });
    await waiting();
    await act_();
    await becomes(ends);
  });

  it('still waits after a look at another thread', async () => {
    const view = chat({
      history: round(1, [{ id: 'a' }, asked('b')]),
      pending: [approval('b')],
    });
    await waiting();
    view.show('c-2');
    await waitFor(() => {
      expect(screen.queryByTestId('work-line')).toBeNull();
    });
    view.show('c-1');
    await waiting();
  });

  // Call ids repeat across rounds: the call an older turn made with the same id was not refused.
  it('refused: an older call with the same id is left as it was', async () => {
    chat({
      history: [
        ...round(1, [{ id: 'b' }, { id: 'z' }]),
        { id: 'msg-9', role: 'user', content: 'again' },
        ...round(10, [{ id: 'a' }, asked('b')]),
      ],
      pending: [approval('b')],
      runs: [() => stream([...say('t', 'All right.'), FINISHED])],
    });
    await screen.findByRole('button', { name: /waiting for you/ });
    await press('button', 'Decline');
    await screen.findByText('All right.');
    expect(rows().map((r) => r.textContent.includes('Refused'))).toEqual([
      false,
      false,
      false,
      true,
    ]);
  });
});

describe('before the history brings the call asked about', () => {
  const paused = () =>
    stream([
      { type: 'RUN_STARTED', threadId: 'c-1', runId: 'r1' },
      ...call('a', 'web_search', 1000, 2000),
      ...call('c', 'web_search', 2000, 3000),
      PAUSED,
    ]);

  async function ask(options: Parameters<typeof chat>[0]) {
    const view = chat({ afterRun: true, ...options });
    await screen.findByText('go');
    sendPrompt('send it');
    await waiting();
    await view.list();
    return view;
  }

  it('cancelled: the line stops waiting', async () => {
    await ask({ pending: [approval('b')], runs: [paused] });
    await press('button', 'Cancel run');
    await becomes('2 steps');
  });

  it('refused: the line ends, and an older call with the same id is left as it was', async () => {
    await ask({
      history: round(1, [{ id: 'b' }]),
      pending: [approval('b')],
      runs: [paused, () => stream([...say('t', 'All right.'), FINISHED])],
    });
    await press('button', 'Decline');
    await screen.findByText('All right.');
    expect(lineOf()).toBe('2 steps');
    expect(screen.queryByText('Refused')).toBeNull();
  });
});

it('Stop ends the line, and the call it cut has no known result', async () => {
  const { posted } = chat({
    runs: [
      () =>
        stream(
          [
            { type: 'RUN_STARTED', threadId: 'c-1', runId: 'r1' },
            ...call('a', 'web_search', 1000, 2000),
            ...start('b', 'shell_exec', 2000),
          ],
          true,
        ),
    ],
  });
  await screen.findByText('go');
  sendPrompt('run it');
  await waitFor(() => {
    expect(lineOf()).toContain('Working');
  });
  fireEvent.click(screen.getByRole('button', { name: i18n.t('chat.composer.stopAria') }));
  await becomes('2 steps · 1 with no known result');
  expect(screen.queryByTestId('work-current')).toBeNull();
  expect(posted).toContain('/agent/runs/r1/cancel');
});

// The refresh a pause starts can land after the answer, though it was read while the call waited.
describe('the history read before the answer lands after it', () => {
  const paused = () =>
    stream([
      { type: 'RUN_STARTED', threadId: 'c-1', runId: 'r1' },
      ...call('a', 'web_search', 1000, 2000),
      ...call('d', 'web_search', 2000, 3000),
      PAUSED,
    ]);
  const snapshot = (made: readonly Made[]) =>
    historyResponse([
      { id: 'msg-0', role: 'user', content: 'go' },
      ...round(1, [{ id: 'a' }, { id: 'd' }, ...made]),
    ]);
  const answered = (id: string, result: Raw): Made => ({
    id,
    name: 'mail__send_message',
    marks: { parked: true },
    result,
  });

  /** The chat paused by a live run, with the refresh of that pause still in flight. */
  async function pausedWithRefreshHeld(
    pending: readonly Approval[],
    fresh: () => Promise<Response>,
    runs: readonly (() => Response)[] = [],
  ) {
    const held = deferred();
    const view = chat({
      afterRun: true,
      pending,
      runs: [paused, ...runs],
      reads: [() => Promise.resolve(historyResponse([])), () => held.promise, fresh],
    });
    await waitFor(() => {
      expect(view.reads()).toBe(1);
    });
    await act(() => Promise.resolve());
    sendPrompt('go');
    await waiting();
    view.finished('r1');
    await view.list();
    expect(view.reads()).toBe(2);
    return {
      ...view,
      landOld: () =>
        act(async () => {
          held.resolve(snapshot(pending.map((p) => asked(p.tool_call_id ?? ''))));
          await new Promise((resolve) => setTimeout(resolve, 20));
        }),
    };
  }

  it('run cancelled: never waits again, and the fresh read tells what did not run', async () => {
    const fresh = deferred();
    const view = await pausedWithRefreshHeld([approval('b')], () => fresh.promise);
    await press('button', 'Cancel run');
    await becomes('2 steps');
    await view.landOld();
    expect(lineOf()).toBe('2 steps');
    await waitFor(() => {
      expect(view.reads()).toBe(3);
    });
    fresh.resolve(snapshot([answered('b', { held: true })]));
    await becomes('3 steps · 1 not run');
  });

  it('run cancelled and the fresh read fails: the line keeps what the answer said', async () => {
    const view = await pausedWithRefreshHeld([approval('b')], () =>
      Promise.reject(new TypeError('offline')),
    );
    await press('button', 'Cancel run');
    await waitFor(() => {
      expect(view.reads()).toBe(3);
    });
    await view.landOld();
    expect(lineOf()).toBe('2 steps');
  });

  it('one of two calls refused: it stays refused while the other waits', async () => {
    const view = await pausedWithRefreshHeld([approval('b'), approval('c')], () =>
      Promise.resolve(snapshot([answered('b', { isError: true, refused: true }), asked('c')])),
    );
    await press('button', 'Decline');
    await screen.findByText('1 of 2');
    await waitFor(() => {
      expect(view.reads()).toBe(3);
    });
    await view.landOld();
    fireEvent.click(screen.getByRole('button', { name: /waiting for you/ }));
    expect(rows().map((r) => r.textContent.includes('Refused'))).toEqual([
      false,
      false,
      true,
      false,
    ]);
  });

  it('a WhatsApp draft declined while a call waits: its row ends', async () => {
    const send = (over: Partial<Made>): Made => ({ id: 'w', name: 'whatsapp__send', ...over });
    chat({
      pending: [approval('b')],
      draft: DRAFT,
      reads: [
        () =>
          Promise.resolve(
            snapshot([send({ marks: { awaitingInput: true }, result: null }), asked('b')]),
          ),
        () =>
          Promise.resolve(
            // The server marks a declined message as a call that never ran.
            snapshot([send({ result: { held: true } }), asked('b')]),
          ),
      ],
    });
    await waiting();
    fireEvent.click(screen.getByRole('button', { name: /waiting for you/ }));
    answerDraft('messageDraft.decline');
    await waitFor(() => {
      expect(rows()[2]?.textContent).toContain('Not run');
    });
    expect(lineOf()).toBe('Paused · waiting for you · 1 not run');
  });

  it('refused, with a run that goes on: that run refreshes, not the answer', async () => {
    const view = await pausedWithRefreshHeld(
      [approval('b')],
      () => Promise.reject(new Error('no read of its own')),
      [() => stream([...say('t', 'All right.'), FINISHED])],
    );
    await press('button', 'Decline');
    await screen.findByText('All right.');
    await view.landOld();
    expect(lineOf()).toBe('2 steps');
    expect(view.reads()).toBe(2);
  });
});

it('shows a question only once the history it belongs to has loaded', async () => {
  const load = deferred();
  const { list } = chat({ pending: [question], reads: [() => load.promise] });
  await list();
  expect(screen.queryByText('Which one?')).toBeNull();
  load.resolve(historyResponse(round(1, [{ id: 'a' }])));
  expect(await screen.findByText('Which one?')).toBeTruthy();
});

// The reply can take as long as sending the message does.
it('a WhatsApp draft answered before a thread switch starts no run in the next thread', async () => {
  const reply = deferred();
  const view = chat({
    history: round(1, [{ id: 'a' }, withheld('w')]),
    draft: DRAFT,
    draftReply: () => reply.promise,
  });
  await screen.findByText(i18n.t('messageDraft.whatsappTitle'));
  answerDraft('messageDraft.approveScheduled');
  await waitFor(() => {
    expect(view.posted).toContain('/api/message-drafts/d1/resolve');
  });
  view.show('c-2');
  await act(async () => {
    reply.resolve(draftAnswer({ status: 'sent', outcome: 'continue', remaining: 0 }));
    await new Promise((resolve) => setTimeout(resolve, 50));
  });
  expect(view.posted).not.toContain('/agent/run');
});

// The reply lands on the next thread, and the answered one is back on screen before the drafts are
// read again: the run that follows is the answered thread's, not the one the reply landed on.
it('a WhatsApp draft whose thread is opened again before it settles resumes its own thread', async () => {
  const reply = deferred();
  const reread = deferred();
  const view = chat({
    history: round(1, [{ id: 'a' }, withheld('w')]),
    draft: DRAFT,
    draftReply: () => reply.promise,
    draftReread: reread.promise,
    runs: [() => stream([FINISHED])],
  });
  await screen.findByText(i18n.t('messageDraft.whatsappTitle'));
  answerDraft('messageDraft.approveScheduled');
  await waitFor(() => {
    expect(view.posted).toContain('/api/message-drafts/d1/resolve');
  });
  view.show('c-2');
  await act(async () => {
    reply.resolve(draftAnswer({ status: 'approved', outcome: 'continue', remaining: 0 }));
    await new Promise((resolve) => setTimeout(resolve, 50));
  });
  view.show('c-1');
  await act(async () => {
    reread.resolve(new Response());
    await new Promise((resolve) => setTimeout(resolve, 50));
  });
  await waitFor(() => {
    expect(view.runBodies.map((body) => (JSON.parse(body) as Raw).threadId)).toEqual(['c-1']);
  });
});
