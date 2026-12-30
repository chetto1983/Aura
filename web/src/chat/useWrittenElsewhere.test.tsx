import { act, fireEvent, render, renderHook, screen, waitFor } from '@testing-library/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import '../i18n/i18n';
import {
  jsonResponse,
  messagesSnapshotResponse,
  sendPrompt,
  sseResponse,
  withTurnSeqs,
} from './__tests__/chatTestHarness';
import { ExternalStoreChat } from './ExternalStoreChat';
import type { CoordinatorRunStatus } from './workers/workerStream';
import { useWrittenElsewhere } from './useWrittenElsewhere';

// What a scheduled run writes in the conversation that is open (internal/cron/dispatch_record.go).

const LOOK = 20_000;

interface Row {
  readonly id: string;
  readonly parentId: string | null;
  readonly role: 'user' | 'assistant';
  readonly content: string;
}

/** A turn after the one before it, as every turn that names no other is written. */
const row = (seq: number, role: Row['role'], content: string, parent = seq - 1): Row => ({
  id: `msg-${String(seq)}`,
  parentId: parent > 0 ? `msg-${String(parent)}` : null,
  role,
  content,
});
const opening = [row(1, 'user', 'remind me'), row(2, 'assistant', 'I will')];
const reminder = row(3, 'assistant', 'Call the dentist');

const seqOf = ({ id }: Row) => Number(id.slice('msg-'.length));

/** The server's side of each thread, and what the page asked it for. */
let threads: Record<string, Row[]>;
let live: string | undefined;
let looks: string[];
let histories: string[];
/** The next answers of the history, in place of what the thread holds. */
let answers: ((signal?: AbortSignal | null) => Promise<Response>)[];
let run: () => Promise<Response>;
/** The body of the last message sent. */
let sentBody: string;
let visibility: DocumentVisibilityState;
let notices: { readonly tag: string; readonly close: ReturnType<typeof vi.fn> }[];

const history = (thread: string) =>
  messagesSnapshotResponse(threads[thread]?.map((r) => ({ ...r })) ?? []);
const refused = () => Promise.resolve(new Response('', { status: 500 }));

/** A request with no answer, which ends only when it is aborted, as a real one does. */
const hanging = (signal?: AbortSignal | null) =>
  new Promise<Response>((_, reject) => {
    signal?.addEventListener('abort', () => {
      reject(new DOMException('aborted', 'AbortError'));
    });
  });

function held() {
  let give: (response: Response) => void = () => undefined;
  const answer = new Promise<Response>((resolve) => {
    give = resolve;
  });
  return { answer: () => answer, give };
}

function server(url: string, init?: RequestInit): Promise<Response> {
  const thread = /^\/threads\/([^/]+)\/messages\?from=1$/.exec(url)?.[1];
  if (thread !== undefined) {
    histories.push(thread);
    return answers.shift()?.(init?.signal) ?? Promise.resolve(history(thread));
  }
  const conversation = /^\/api\/conversations\/([^/]+)$/.exec(url)?.[1];
  if (conversation !== undefined) {
    looks.push(conversation);
    const last = Math.max(0, ...(threads[conversation] ?? []).map(seqOf));
    return Promise.resolve(
      jsonResponse({
        ID: conversation,
        TitleSet: true,
        ...(last > 0 ? { last_seq: last } : {}),
        ...(live !== undefined ? { live_run_id: live } : {}),
      }),
    );
  }
  if (url === '/agent/run' && init?.method === 'POST') {
    sentBody = init.body as string;
    return run();
  }
  return Promise.resolve(jsonResponse([]));
}

/** A turn of the page that starts from the user turn `head` and ends on `leaf`. */
const turn = (text: string, head: number, leaf: number) =>
  sseResponse(
    withTurnSeqs(
      [
        { type: 'RUN_STARTED', threadId: 'c-1', runId: 'run-1' },
        { type: 'TEXT_MESSAGE_START', messageId: 'live' },
        { type: 'TEXT_MESSAGE_CONTENT', messageId: 'live', delta: text },
        { type: 'TEXT_MESSAGE_END', messageId: 'live' },
        { type: 'RUN_FINISHED', threadId: 'c-1', runId: 'run-1', outcome: { type: 'success' } },
      ],
      head,
      leaf,
    ),
  );

/** The run the workers' stream reports: what this file's chat is told. */
const watched = vi.hoisted(() => ({ coordinator: undefined as CoordinatorRunStatus | undefined }));
vi.mock('./workers/useWorkerStatuses', () => ({
  useWorkerStatuses: (conversationId: string) => ({
    conversationId,
    statuses: new Map(),
    ...(watched.coordinator === undefined ? {} : { coordinator: watched.coordinator }),
  }),
}));

function open(thread = 'c-1') {
  // As the app's own (queryClient.ts): no read of its own when the page comes back.
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false, refetchOnWindowFocus: false } },
  });
  const chat = (id: string, coordinator?: CoordinatorRunStatus) => {
    watched.coordinator = coordinator;
    return (
      <QueryClientProvider client={client}>
        <ExternalStoreChat threadId={id} />
      </QueryClientProvider>
    );
  };
  const view = render(chat(thread));
  return {
    unmount: view.unmount,
    show: (id: string, coordinator?: CoordinatorRunStatus) => {
      view.rerender(chat(id, coordinator));
    },
  };
}

const pass = (ms: number) => act(() => vi.advanceTimersByTimeAsync(ms));

async function opened() {
  const view = open();
  await screen.findByText('I will');
  // The look that follows the load.
  await pass(50);
  return view;
}

function turnTo(to: DocumentVisibilityState) {
  visibility = to;
  act(() => {
    document.dispatchEvent(new Event('visibilitychange', { bubbles: true }));
  });
}

const closed = () => notices.filter((n) => n.close.mock.calls.length > 0).map((n) => n.tag);

/** The messages on screen, in order, by the id the runtime knows them by. */
const drawn = () =>
  [...document.querySelectorAll<HTMLElement>('[data-message-id]')].map(
    (element) => element.dataset.messageId,
  );

beforeEach(() => {
  vi.useFakeTimers({ shouldAdvanceTime: true });
  threads = {
    'c-1': [...opening],
    'c-2': [row(1, 'user', 'other'), row(2, 'assistant', 'thread')],
  };
  live = undefined;
  looks = [];
  histories = [];
  answers = [];
  run = () => Promise.resolve(turn('done', 3, 4));
  sentBody = '';
  visibility = 'visible';
  notices = ['run-c-1', 'run-c-1-r1', 'run-c-2'].map((tag) => ({ tag, close: vi.fn() }));
  vi.spyOn(document, 'visibilityState', 'get').mockImplementation(() => visibility);
  vi.stubGlobal('fetch', vi.fn(server));
  Object.defineProperty(navigator, 'serviceWorker', {
    configurable: true,
    value: {
      getRegistration: () => Promise.resolve({ getNotifications: () => Promise.resolve(notices) }),
    },
  });
});

afterEach(() => {
  Reflect.deleteProperty(navigator, 'serviceWorker');
  vi.useRealTimers();
  vi.restoreAllMocks();
  vi.unstubAllGlobals();
});

describe('a result written in the open conversation', () => {
  it('shows by itself, and reads the history only for it', async () => {
    await opened();
    looks = [];
    await pass(LOOK);
    expect(looks).toEqual(['c-1']);
    expect(histories).toEqual(['c-1']);

    threads['c-1']?.push(reminder);
    await pass(LOOK);
    expect(screen.getByText('Call the dentist')).toBeTruthy();
    await pass(2 * LOOK);
    expect(histories).toEqual(['c-1', 'c-1']);
  });

  it('shows two in a row, each after the one before', async () => {
    await opened();
    threads['c-1']?.push(reminder);
    await pass(LOOK);
    threads['c-1']?.push(row(4, 'assistant', 'The report is ready'));
    await pass(LOOK);
    expect(drawn()).toEqual(['msg-1', 'msg-2', 'msg-3', 'msg-4']);
    expect(histories).toHaveLength(3);
  });

  it('shows at once when the page comes back in front, which asks nothing while hidden', async () => {
    await opened();
    turnTo('hidden');
    looks = [];
    threads['c-1']?.push(reminder);
    await pass(5 * LOOK);
    expect(looks).toEqual([]);
    expect(histories).toEqual(['c-1']);

    turnTo('visible');
    await pass(50);
    expect(screen.getByText('Call the dentist')).toBeTruthy();
    expect(looks).toEqual(['c-1']);
  });

  it('shows after a read that failed', async () => {
    await opened();
    threads['c-1']?.push(reminder);
    answers = [refused];
    await pass(LOOK);
    expect(histories).toHaveLength(2);
    expect(screen.queryByText('Call the dentist')).toBeNull();
    expect(screen.getByText('I will')).toBeTruthy();
    await pass(LOOK);
    expect(screen.getByText('Call the dentist')).toBeTruthy();
  });

  it('shows from a history slower than the time between two looks, asked for once', async () => {
    await opened();
    const slow = held();
    answers = [slow.answer];
    threads['c-1']?.push(reminder);
    await pass(LOOK);
    looks = [];
    await pass(LOOK + 5000);
    expect(looks).toEqual([]);
    expect(histories).toHaveLength(2);
    slow.give(history('c-1'));
    await pass(50);
    expect(screen.getByText('Call the dentist')).toBeTruthy();
    // The next look counts from the end of this one.
    await pass(LOOK - 1000);
    expect(looks).toEqual([]);
    await pass(1000);
    expect(looks).toEqual(['c-1']);
    expect(histories).toHaveLength(2);
  });

  it('gives up a request that hangs after 30 seconds, and looks again', async () => {
    await opened();
    answers = [hanging];
    threads['c-1']?.push(reminder);
    await pass(LOOK);
    looks = [];
    await pass(30_000 + LOOK - 1000);
    expect(looks).toEqual([]);
    expect(screen.queryByText('Call the dentist')).toBeNull();
    await pass(1000);
    expect(looks).toEqual(['c-1']);
    expect(histories).toHaveLength(3);
    expect(screen.getByText('Call the dentist')).toBeTruthy();
  });

  it('asks again, from the start, when the page was hidden during a slow read', async () => {
    await opened();
    const slow = held();
    answers = [slow.answer];
    threads['c-1']?.push(reminder);
    await pass(LOOK);
    turnTo('hidden');
    slow.give(history('c-1'));
    await pass(2 * LOOK);
    expect(screen.queryByText('Call the dentist')).toBeNull();
    expect(histories).toHaveLength(2);
    turnTo('visible');
    await pass(50);
    expect(screen.getByText('Call the dentist')).toBeTruthy();
    expect(histories).toHaveLength(3);
  });

  it('shows in a conversation whose first load failed', async () => {
    answers = [refused];
    open();
    await pass(LOOK);
    expect(screen.getByText('I will')).toBeTruthy();
  });

  it('leaves alone what the person is typing and the messages already drawn', async () => {
    await opened();
    const said = screen.getByText('I will');
    const composer = screen.getByPlaceholderText<HTMLTextAreaElement>('Ask Aura');
    fireEvent.change(composer, { target: { value: 'half a sentence' } });
    fireEvent.click(screen.getByRole('button', { name: 'Edit' }));
    fireEvent.input(await screen.findByRole('textbox', { name: 'Edit message' }), {
      target: { value: 'remind me tomorrow' },
    });

    threads['c-1']?.push(reminder);
    await pass(LOOK);
    expect(screen.getByText('Call the dentist')).toBeTruthy();
    expect(screen.getByText('I will')).toBe(said);
    expect(composer.value).toBe('half a sentence');
    expect(screen.getByRole<HTMLTextAreaElement>('textbox', { name: 'Edit message' }).value).toBe(
      'remind me tomorrow',
    );
  });
});

describe('a result and a turn of the page', () => {
  /** What the server holds after the turn: the reminder arrived in the middle of it. */
  const after = [
    ...opening,
    row(3, 'user', 'and now?'),
    row(4, 'assistant', 'Call the dentist'),
    row(5, 'assistant', 'done'),
  ];

  it('waits for the turn, then shows with it, on the same messages', async () => {
    const view = await opened();
    const stream = held();
    run = stream.answer;
    sendPrompt('and now?');
    await screen.findByText('and now?');
    threads['c-1'] = after;
    looks = [];
    await pass(3 * LOOK);
    expect(looks).toEqual([]);
    expect(histories).toEqual(['c-1']);

    stream.give(turn('done', 3, 5));
    await screen.findByText('done');
    // The conversation's stream says that the run is over (useWorkerReportRefresh).
    view.show('c-1', { run_id: 'run-1', status: 'finished' });
    await waitFor(() => {
      expect(screen.getByText('Call the dentist')).toBeTruthy();
    });
    expect(screen.queryByText('2 / 2')).toBeNull();
    await pass(2 * LOOK);
    expect(histories).toEqual(['c-1', 'c-1']);
  });

  it('shows also when nothing says that the turn is over', async () => {
    await opened();
    run = () => {
      threads['c-1'] = after;
      // The last turn the run reports comes after the reminder.
      return Promise.resolve(turn('done', 3, 5));
    };
    sendPrompt('and now?');
    await screen.findByText('done');
    await pass(LOOK);
    expect(screen.getByText('Call the dentist')).toBeTruthy();
    expect(screen.queryByText(/^\d \/ \d$/)).toBeNull();
  });

  // A result waits for the answer that runs, and its notice does not (internal/cron/record_wait.go).
  it('shows a second after the answer it waited for', async () => {
    await opened();
    const stream = held();
    run = stream.answer;
    sendPrompt('and now?');
    await screen.findByText('and now?');
    await pass(50);
    threads['c-1'] = [...opening, row(3, 'user', 'and now?'), row(4, 'assistant', 'done')];
    stream.give(turn('done', 3, 4));
    await screen.findByText('done');
    threads['c-1'].push(row(5, 'assistant', 'Call the dentist'));
    await pass(1100);
    expect(screen.getByText('Call the dentist')).toBeTruthy();
    expect(histories).toEqual(['c-1', 'c-1']);
  });

  // The server puts the message after the result (internal/agui/server_run_branch.go).
  it('shows a result before a message sent without having seen it', async () => {
    await opened();
    turnTo('hidden');
    notices = [{ tag: 'run-c-1-r2', close: vi.fn() }];
    threads['c-1']?.push(reminder);
    const slow = held();
    answers = [slow.answer];
    turnTo('visible');
    await pass(50);
    expect(histories).toHaveLength(2);
    const before = history('c-1');
    const stream = held();
    run = stream.answer;
    sendPrompt('and now?');
    await screen.findByText('and now?');
    const sent = JSON.parse(sentBody) as { aura: { parent_seq: number } };
    expect(sent.aura.parent_seq).toBe(2);
    // The history asked for before the send does not go over it.
    slow.give(before);
    await pass(100);
    expect(screen.getByText('and now?')).toBeTruthy();
    expect(screen.queryByText('Call the dentist')).toBeNull();

    threads['c-1']?.push(row(4, 'user', 'and now?'), row(5, 'assistant', 'done'));
    stream.give(turn('done', 4, 5));
    const done = await screen.findByText('done');
    // The run says that it ended on the last turn. The result before it is still not on screen.
    expect(screen.queryByText('Call the dentist')).toBeNull();
    expect(closed()).toEqual([]);

    await pass(LOOK);
    const texts = ['remind me', 'I will', 'Call the dentist', 'and now?', 'done'];
    const places = texts.map((text) => screen.getByText(text));
    places.slice(1).forEach((place, index) => {
      expect(places[index]?.compareDocumentPosition(place)).toBe(Node.DOCUMENT_POSITION_FOLLOWING);
    });
    expect(drawn()).toHaveLength(5);
    expect(screen.getByText('done')).toBe(done);
    expect(screen.queryByText(/^\d \/ \d$/)).toBeNull();
    expect(closed()).toEqual(['run-c-1-r2']);

    run = () => Promise.resolve(turn('fine', 6, 7));
    sendPrompt('thanks');
    await screen.findByText('fine');
    expect((JSON.parse(sentBody) as typeof sent).aura.parent_seq).toBe(5);
  });

  it('leaves a run the page does not watch to end', async () => {
    await opened();
    live = 'run-elsewhere';
    threads['c-1']?.push(reminder);
    await pass(LOOK);
    expect(histories).toEqual(['c-1']);
    live = undefined;
    await pass(LOOK);
    expect(screen.getByText('Call the dentist')).toBeTruthy();
  });
});

// An answer to a card and a steer put their own words on the list, by other hooks.
it.each([
  ['an answer goes out', { busy: true }],
  ['a steer is added', { messages: [{ role: 'user', content: 'rather by mail' } as const] }],
])('drops the history when %s while it is read', async (_, change) => {
  const setMessages = vi.fn();
  const slow = held();
  answers = [slow.answer];
  const chat = {
    threadId: 'c-1',
    loaded: true,
    busy: false,
    messages: [],
    historySeqRef: { current: 0 },
    historyRequestRef: { current: 1 },
    setMessages,
    onShown: () => Promise.resolve(),
    onLook: () => undefined,
  };
  const { rerender } = renderHook(useWrittenElsewhere, { initialProps: chat });
  await pass(50);
  expect(histories).toEqual(['c-1']);
  rerender({ ...chat, ...change } as typeof chat);
  slow.give(history('c-1'));
  await pass(50);
  expect(setMessages).not.toHaveBeenCalled();
  expect(closed()).toEqual([]);

  rerender(chat);
  await pass(LOOK);
  expect(setMessages).toHaveBeenCalledOnce();
});

it('leaves the person on the branch they went back to', async () => {
  threads['c-1'] = [
    row(1, 'user', 'first question'),
    row(2, 'assistant', 'first answer'),
    row(3, 'user', 'asked again', 0),
    row(4, 'assistant', 'second answer'),
  ];
  open();
  await screen.findByText('second answer');
  await pass(50);
  fireEvent.click(screen.getByRole('button', { name: 'Previous branch' }));
  await screen.findByText('first answer');
  threads['c-1'].push(row(5, 'assistant', 'Call the dentist'));
  await pass(2 * LOOK);
  expect(screen.getByText('first answer')).toBeTruthy();

  fireEvent.click(screen.getByRole('button', { name: 'Next branch' }));
  await pass(LOOK);
  expect(screen.getByText('Call the dentist')).toBeTruthy();
});

it('drops a read on its way when another conversation is opened', async () => {
  const view = await opened();
  const slow = held();
  answers = [slow.answer];
  threads['c-1']?.push(reminder);
  turnTo('hidden');
  notices.push({ tag: 'run-c-1-r2', close: vi.fn() });
  turnTo('visible');
  await pass(50);
  expect(histories).toEqual(['c-1', 'c-1']);
  const late = history('c-1');
  view.show('c-2');
  await screen.findByText('thread');
  slow.give(late);
  await pass(LOOK);
  expect(drawn()).toEqual(['msg-1', 'msg-2']);
  expect(screen.queryByText('Call the dentist')).toBeNull();
  expect(closed()).not.toContain('run-c-1-r2');
});

describe("the notices of the conversation's runs", () => {
  it('close once it has loaded, on a page in front', async () => {
    visibility = 'hidden';
    await opened();
    expect(closed()).toEqual([]);
    turnTo('visible');
    await pass(50);
    expect(closed()).toEqual(['run-c-1', 'run-c-1-r1']);
  });

  it('stay while its history cannot be read, and close with the read that shows the result', async () => {
    await opened();
    turnTo('hidden');
    notices = [{ tag: 'run-c-1-r2', close: vi.fn() }];
    threads['c-1']?.push(reminder);
    answers = [refused];
    turnTo('visible');
    await pass(LOOK - 1000);
    expect(histories).toHaveLength(2);
    expect(closed()).toEqual([]);
    await pass(1000);
    expect(screen.getByText('Call the dentist')).toBeTruthy();
    expect(closed()).toEqual(['run-c-1-r2']);
  });

  it('stay when the conversation could not be loaded', async () => {
    answers = [refused, refused];
    open();
    await waitFor(() => {
      expect(histories).toHaveLength(2);
    });
    await pass(1000);
    expect(closed()).toEqual([]);
  });

  it('stay for a result of a turn still going on', async () => {
    await opened();
    const stream = held();
    run = stream.answer;
    sendPrompt('and now?');
    await screen.findByText('and now?');
    turnTo('hidden');
    notices = [{ tag: 'run-c-1-r2', close: vi.fn() }];
    turnTo('visible');
    await pass(LOOK);
    expect(closed()).toEqual([]);
    stream.give(turn('done', 3, 4));
    await screen.findByText('done');
    await pass(LOOK);
    expect(closed()).toEqual(['run-c-1-r2']);
  });
});

it('stops asking when the chat is closed', async () => {
  const view = await opened();
  view.unmount();
  looks = [];
  turnTo('visible');
  await pass(2 * LOOK);
  expect(looks).toEqual([]);
});
