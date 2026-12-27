import type { ComponentProps } from 'react';
import { act, fireEvent, render, within } from '@testing-library/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { vi } from 'vitest';
import type { Approval } from '../../approvals/useApprovals';
import { ExternalStoreChat } from '../ExternalStoreChat';
import { THREAD_ATTRIBUTE } from '../useHeldCard';
import { jsonResponse, sseResponse, withTurnSeqs } from './chatTestHarness';

// The pages of a main chat over a server that holds its turns and cuts them as the real one does.

export interface Turn {
  readonly seq: number;
  readonly role: 'user' | 'assistant';
  readonly content: string;
}

export const MAIN = 'main-1';
/** The server's part, small enough to draw many. */
export const PART = 10;
/** What the server holds and what it was asked; `reset` empties it before a test. */
export const server = {
  turns: [] as Turn[],
  /** What the pages asked the history for, in order. */
  asked: [] as string[],
  /** Answers the next history reads in place of the server, in order. */
  answers: [] as (() => Promise<Response>)[],
  live: undefined as string | undefined,
  approvals: [] as Approval[],
  runs: [] as (() => Promise<Response>)[],
  sent: [] as { readonly url: string; readonly body: Record<string, unknown> }[],
};

export function reset() {
  Object.assign(server, {
    turns: talk(40),
    asked: [],
    answers: [],
    live: undefined,
    approvals: [],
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
  const end = number('before') || server.turns.length + 1;
  const cut = number('from') || Math.max(1, end - Math.min(number('turns'), PART));
  const first = server.turns.findLast((t) => t.role === 'user' && t.seq <= cut)?.seq ?? 1;
  return jsonResponse({
    type: 'MESSAGES_SNAPSHOT',
    messages: server.turns
      .filter((t) => t.seq >= first && t.seq < end)
      .map((t) => ({
        id: `msg-${String(t.seq)}`,
        parentId: t.seq > first ? `msg-${String(t.seq - 1)}` : null,
        role: t.role,
        content: t.content,
        createdAt: '2026-12-27T09:00:00Z',
      })),
    firstSeq: server.turns.length === 0 ? 0 : first,
    earlier: server.turns.length > 0 && first > 1,
  });
}

function respond(url: string, init?: RequestInit): Promise<Response> {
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
  if (pathname === '/api/approvals') return Promise.resolve(jsonResponse(server.approvals));
  if (init?.method === 'POST') {
    const body = typeof init.body === 'string' ? (JSON.parse(init.body) as object) : {};
    server.sent.push({ url: pathname, body: { ...body } });
    if (pathname === '/agent/run') {
      return server.runs.shift()?.() ?? Promise.resolve(new Response('busy', { status: 409 }));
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
  if (/^\/api\/conversations\/[^/]+$/.test(pathname)) {
    return Promise.resolve(
      jsonResponse({
        ID: pathname.split('/').at(-1),
        TitleSet: true,
        ...(server.turns.length > 0 ? { last_seq: server.turns.length } : {}),
        ...(server.live !== undefined ? { live_run_id: server.live } : {}),
      }),
    );
  }
  return Promise.resolve(jsonResponse([]));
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

type Props = Partial<ComponentProps<typeof ExternalStoreChat>>;
const DEFAULTS: Props = { mainChat: true };

export function open(props: Props = DEFAULTS) {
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
    page: view.container,
    send: (text: string) => {
      const field = within(view.container).getByRole('textbox');
      fireEvent.change(field, { target: { value: text } });
      fireEvent.keyDown(field, { key: 'Enter', code: 'Enter' });
    },
    show: (now: Props) => {
      view.rerender(chat(now));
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
