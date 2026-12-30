import type { ComponentProps } from 'react';
import { act, fireEvent, render, within } from '@testing-library/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { MemoryRouter } from 'react-router';
import { vi } from 'vitest';
import type { MailFollow } from '../../activity/followsApi';
import type { Approval } from '../../approvals/useApprovals';
import { ExternalStoreChat } from '../ExternalStoreChat';
import { ComposerDraftKeyContext } from '../unsentText';
import { THREAD_ATTRIBUTE } from '../useHeldCard';
import type { CoordinatorRunStatus } from '../workers/workerStream';
import { jsonResponse, sseResponse, withTurnSeqs } from './chatTestHarness';

// The pages of a main chat over a server that holds its turns and cuts them as the real one does.

export interface Turn {
  readonly seq: number;
  readonly role: 'user' | 'assistant';
  readonly content: string;
  readonly attachmentIds?: readonly string[];
  /** When it was stored; 9:00 when the test does not care. */
  readonly createdAt?: string;
  /** Aura wrote it by herself, and what it told of the person's followed mail. */
  readonly record?: boolean;
  readonly follows?: unknown;
  /** The channel its push failed on. */
  readonly undelivered?: string;
}

export const MAIN = 'main-1';
/** The server's part, small enough to draw many. */
export const PART = 10;
/** And what it gives from a turn on. */
const STRETCH = 20;
/** What the server holds and what it was asked; `reset` empties it before a test. */
export const server = {
  turns: [] as Turn[],
  /** Gives as many turns as it is asked for, as the real one does. */
  whole: false,
  /** What the pages asked the history for, in order. */
  asked: [] as string[],
  /** Answers the next history reads in place of the server, in order. */
  answers: [] as (() => Promise<Response>)[],
  live: undefined as string | undefined,
  /** The turn the last /clear stands after, and what the next one answers. */
  cleared: 0,
  clearStatus: 200,
  compactStatus: 200,
  /** The tokens of the last request and what could not be shortened, until a summary or a /clear. */
  fill: 0,
  rot: [] as Record<string, unknown>[],
  /** Has a summary of the first two turns, until a /clear stands after it. */
  compacted: false,
  approvals: [] as Approval[],
  /** The person's followed mail, or the status their read answers with. */
  follows: [] as MailFollow[] | number,
  /** Answer the next reads of them in place of the server, in order. */
  followReads: [] as (() => Promise<Response>)[],
  /** Nothing gets to the server. */
  down: false,
  /** Answers a choice on one; 200 leaves the mail in `chosen`'s state. */
  answerStatus: 200,
  chosen: 'open' as MailFollow['state'],
  runs: [] as (() => Promise<Response>)[],
  sent: [] as { readonly url: string; readonly body: Record<string, unknown> }[],
};

export function reset() {
  Object.assign(server, {
    turns: talk(40),
    whole: false,
    asked: [],
    answers: [],
    live: undefined,
    cleared: 0,
    clearStatus: 200,
    compactStatus: 200,
    fill: 0,
    rot: [],
    compacted: false,
    approvals: [],
    follows: [],
    followReads: [],
    down: false,
    answerStatus: 200,
    chosen: 'open',
    runs: [],
    sent: [],
  });
  vi.stubGlobal('fetch', vi.fn(respond));
}

export const talk = (last: number) =>
  Array.from({ length: last }, (_, i): Turn => {
    const seq = i + 1;
    return { seq, role: seq % 2 === 1 ? 'user' : 'assistant', content: `turn ${String(seq)}` };
  });

export function part(query: URLSearchParams) {
  const number = (name: string) => Number(query.get(name) ?? 0);
  const upTo = (most: number) => (server.whole ? number('turns') : Math.min(number('turns'), most));
  const beginning = (seq: number) =>
    server.turns.findLast((t) => t.role === 'user' && t.seq <= seq)?.seq ?? 1;
  const last = server.turns.length;
  const from = number('from');
  let end = number('before') || last + 1;
  if (from > 0 && query.has('turns') && from + upTo(STRETCH) <= last)
    end = beginning(from + upTo(STRETCH));
  const first = beginning(from || Math.max(1, end - upTo(PART)));
  return jsonResponse({
    type: 'MESSAGES_SNAPSHOT',
    messages: server.turns
      .filter((t) => t.seq >= first && t.seq < end)
      .map((t) => ({
        id: `msg-${String(t.seq)}`,
        parentId: t.seq > first ? `msg-${String(t.seq - 1)}` : null,
        role: t.role,
        content: t.content,
        ...(t.record === undefined ? {} : { record: t.record }),
        ...(t.follows === undefined ? {} : { follows: t.follows }),
        ...(t.undelivered === undefined ? {} : { undelivered: t.undelivered }),
        ...(t.attachmentIds === undefined ? {} : { attachmentIds: t.attachmentIds }),
        createdAt: t.createdAt ?? '2026-12-27T09:00:00Z',
      })),
    firstSeq: server.turns.length === 0 ? 0 : first,
    earlier: server.turns.length > 0 && first > 1,
    ...(from > 0 && end <= last ? { later: true } : {}),
  });
}

function respond(url: string, init?: RequestInit): Promise<Response> {
  if (server.down) return Promise.reject(new TypeError('Failed to fetch'));
  const { pathname, searchParams, search } = new URL(url, 'http://x');
  if (pathname === `/threads/${MAIN}/messages` || pathname === '/threads/other/messages') {
    server.asked.push(search);
    const answer = server.answers.shift()?.() ?? Promise.resolve(part(searchParams));
    const left = new Promise<never>((_, reject) => {
      init?.signal?.addEventListener('abort', () => {
        reject(new DOMException('left', 'AbortError'));
      });
    });
    return Promise.race([answer, left]);
  }
  // No run outlives its server.
  if (pathname.startsWith('/agent/runs/') && init?.method !== 'POST')
    return Promise.resolve(new Response('', { status: 404 }));
  if (pathname.startsWith('/api/mail-follows'))
    return server.followReads.shift()?.() ?? Promise.resolve(followed(pathname, init));
  if (pathname === '/api/approvals') return Promise.resolve(jsonResponse(server.approvals));
  if (init?.method === 'POST') {
    const body = typeof init.body === 'string' ? (JSON.parse(init.body) as object) : {};
    server.sent.push({ url: pathname, body: { ...body } });
    if (pathname === '/agent/run') {
      return server.runs.shift()?.() ?? Promise.resolve(new Response('busy', { status: 409 }));
    }
    if (pathname.endsWith('/clear')) {
      if (server.clearStatus !== 200)
        return Promise.resolve(new Response('no', { status: server.clearStatus }));
      server.cleared = server.turns.length;
      Object.assign(server, { fill: 0, rot: [] });
      return Promise.resolve(jsonResponse({ cleared_seq: server.cleared }));
    }
    if (pathname.endsWith('/compact')) {
      if (server.compactStatus !== 200)
        return Promise.resolve(new Response('no', { status: server.compactStatus }));
      Object.assign(server, { fill: 0, rot: [] });
      return Promise.resolve(jsonResponse({ source_turns: 2, made_at_seq: 2, summary: 's' }));
    }
    if (pathname.endsWith('/steer')) {
      const text = 'text' in body && typeof body.text === 'string' ? body.text : '';
      server.turns = [
        ...server.turns,
        { seq: server.turns.length + 1, role: 'user', content: text },
      ];
    }
    return Promise.resolve(new Response('{}', { status: 202 }));
  }
  if (pathname.endsWith('/compaction') && server.compacted && server.cleared === 0)
    return Promise.resolve(jsonResponse({ source_turns: 2, made_at_seq: 2, summary: 's' }));
  if (pathname.endsWith('/rot-events')) return Promise.resolve(jsonResponse(server.rot));
  if (/^\/api\/conversations\/[^/]+$/.test(pathname)) {
    return Promise.resolve(
      jsonResponse({
        ID: pathname.split('/').at(-1),
        TitleSet: true,
        LastInputTokens: server.fill,
        ...(server.cleared > 0 ? { ClearedSeq: server.cleared } : {}),
        ...(server.turns.length > 0 ? { last_seq: server.turns.length } : {}),
        ...(server.live !== undefined ? { live_run_id: server.live } : {}),
      }),
    );
  }
  return Promise.resolve(jsonResponse([]));
}

function followed(pathname: string, init?: RequestInit): Response {
  const { follows } = server;
  if (init?.method !== 'POST')
    return typeof follows === 'number'
      ? new Response('no', { status: follows })
      : jsonResponse(follows);
  const body = typeof init.body === 'string' ? (JSON.parse(init.body) as object) : {};
  server.sent.push({ url: pathname, body: { ...body } });
  if (server.answerStatus !== 200) return new Response('{}', { status: server.answerStatus });
  if (typeof follows !== 'number') {
    server.follows = follows.map((row) =>
      pathname.includes(`/${String(row.id)}/`) ? { ...row, state: server.chosen } : row,
    );
  }
  return jsonResponse({});
}

export function answering(text: string, head: number, leaf: number) {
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

export function held(give = () => Promise.resolve(new Response('', { status: 500 }))) {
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

/** The run the workers' stream reports: what this file's chat is told. */
const watched = vi.hoisted(() => ({ coordinator: undefined as CoordinatorRunStatus | undefined }));
vi.mock('../workers/useWorkerStatuses', () => ({
  useWorkerStatuses: (conversationId: string) => ({
    conversationId,
    statuses: new Map(),
    ...(watched.coordinator === undefined ? {} : { coordinator: watched.coordinator }),
  }),
}));

type Props = Partial<ComponentProps<typeof ExternalStoreChat>>;
const DEFAULTS: Props = { mainChat: true };

/** `coordinator`: the run the workers' stream reports as the chat opens. `draftKey`: whose text the
 * composer keeps, as the shell says it. */
export function open(
  props: Props = DEFAULTS,
  coordinator?: CoordinatorRunStatus,
  draftKey: string | null = null,
) {
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false, refetchOnWindowFocus: false } },
  });
  watched.coordinator = coordinator;
  const chat = (now: Props, key: string | null) => (
    <QueryClientProvider client={client}>
      <MemoryRouter>
        <ComposerDraftKeyContext value={key}>
          <ExternalStoreChat threadId={MAIN} {...now} />
        </ComposerDraftKeyContext>
      </MemoryRouter>
    </QueryClientProvider>
  );
  const view = render(chat(props, draftKey));
  return {
    client,
    page: view.container,
    send: (text: string) => {
      const field = within(view.container).getByRole('textbox');
      fireEvent.change(field, { target: { value: text } });
      fireEvent.keyDown(field, { key: 'Enter', code: 'Enter' });
    },
    show: (now: Props, key = draftKey) => {
      view.rerender(chat(now, key));
    },
  };
}

export const drawn = (page: ParentNode = document) =>
  [...page.querySelectorAll<HTMLElement>('[data-message-id]')].map(
    (element) => /turn \d+|Hello from the (phone|computer)/.exec(element.textContent)?.[0] ?? '',
  );
export const thread = () => {
  const viewport = document.querySelector<HTMLElement>(`[${THREAD_ATTRIBUTE}]`);
  if (viewport === null) throw new Error('no thread');
  return viewport;
};
export function scrollTo(top: number) {
  thread().scrollTop = top;
  fireEvent.scroll(thread());
}
export const settle = (ms = 50) => act(() => new Promise((resolve) => setTimeout(resolve, ms)));
