import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { act, cleanup, fireEvent, render, screen, within } from '@testing-library/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import i18n from '../../i18n/i18n';
import { keepEdits } from '../messageEdits';
import { APPROVALS_KEY, useApprovals, type Approval } from '../useApprovals';
import { mail, MAIL_TOOL } from './approvalCardHarness';
import { ThreadCards } from './ThreadCards';

// A message corrected while the page keeps reading which approvals still wait: the reads are
// useApprovals' own, and each is answered when the test says so.

const NONE: readonly Approval[] = [];

let client: QueryClient;
let lists: ((rows: readonly Approval[]) => void)[] = [];
let posts: unknown[] = [];

/** As the browser's: a request its caller gave up rejects, whatever the server still answers. */
function listRead(signal: AbortSignal | null | undefined) {
  return new Promise<Response>((resolve, reject) => {
    signal?.addEventListener('abort', () => {
      reject(new DOMException('aborted', 'AbortError'));
    });
    lists.push((rows) => {
      resolve(new Response(JSON.stringify(rows), { status: 200 }));
    });
  });
}

beforeEach(async () => {
  await i18n.changeLanguage('en');
  vi.useFakeTimers();
  client = new QueryClient();
  lists = [];
  posts = [];
  vi.stubGlobal(
    'fetch',
    vi.fn((url: string, init?: RequestInit) => {
      if (url === '/api/approvals') return listRead(init?.signal);
      if (url.endsWith('/message')) {
        const fields = [
          { name: 'subject', value: 'Offerta' },
          { name: 'body', value: 'Ciao,\nsaluti' },
        ];
        return Promise.resolve(new Response(JSON.stringify({ fields }), { status: 200 }));
      }
      posts.push(JSON.parse(init?.body as string));
      return Promise.resolve(new Response('{"outcome":"continue","remaining":0}', { status: 200 }));
    }),
  );
});
afterEach(() => {
  cleanup();
  client.clear();
  keepEdits(new Set());
  vi.useRealTimers();
  vi.unstubAllGlobals();
});

async function pass(ms: number) {
  await act(async () => {
    await vi.advanceTimersByTimeAsync(ms);
  });
}

async function answer(read: number, ...rows: readonly Approval[]) {
  lists[read]?.(rows);
  await pass(10);
}

/** Asks for the list again, as a decision does: a read on its way is given up. */
async function askAgain() {
  void client.invalidateQueries({ queryKey: [APPROVALS_KEY] });
  await pass(0);
}

function Thread({ isStreaming }: { readonly isStreaming: boolean }) {
  const { data = NONE } = useApprovals();
  return <ThreadCards approvals={data} isStreaming={isStreaming} />;
}

const thread = (isStreaming = false) => (
  <QueryClientProvider client={client}>
    <Thread isStreaming={isStreaming} />
  </QueryClientProvider>
);

async function open(...rows: readonly Approval[]) {
  const view = render(thread());
  await answer(0, ...rows);
  await pass(600);
  return view;
}

const values = () => screen.getByTestId('approval-args');
async function press(name: string, ms = 10) {
  act(() => {
    screen.getByRole('button', { name }).click();
  });
  await pass(ms);
}

describe('a message corrected while the list is read', () => {
  it('an older list that arrives late drops no saved correction', async () => {
    await open(mail('m1'));
    await askAgain();
    await press('Edit');
    fireEvent.change(screen.getByLabelText('subject'), { target: { value: 'Nuova' } });
    await press('Save', 600);
    await askAgain();
    expect(lists).toHaveLength(3);

    await answer(1);
    expect(within(values()).getByText('Nuova')).toBeTruthy();
    expect(within(values()).getByText('Edited')).toBeTruthy();
    await answer(2, mail('m1'));
    await press('Send');
    expect(posts).toEqual([
      {
        action: 'accept',
        content: `gateway_scope:once:${MAIL_TOOL}`,
        edits: { subject: 'Nuova' },
      },
    ]);
  });
});

describe('a card whose message was answered elsewhere', () => {
  const GONE = 'Send a message · anna@x.test · No longer waiting';
  const spoken = () => screen.getByRole('status');

  it('says so, in the thread and to a reader, when it goes with the text being written', async () => {
    await open(mail('m1'));
    expect(spoken().textContent).toBe('');
    await press('Edit');
    fireEvent.change(screen.getByLabelText('subject'), { target: { value: 'Mai inviata' } });
    await askAgain();
    await answer(1);
    expect(screen.queryByTestId('approval-args')).toBeNull();
    expect(spoken().textContent).toBe(GONE);
    expect(spoken().classList.contains('sr-only')).toBe(false);
    expect(posts).toEqual([]);

    // The next list changes nothing, and the next card takes its place.
    await askAgain();
    await answer(2);
    expect(spoken().textContent).toBe(GONE);
    await askAgain();
    await answer(3, mail('m2'));
    expect(spoken().classList.contains('sr-only')).toBe(true);
  });

  it('says it also of a shared card that goes whole, of a line closed over its fields', async () => {
    await open(mail('m1'), mail('m2'));
    await press('Edit');
    act(() => {
      screen.getAllByRole('button', { name: /^Send a message/ })[1]?.click();
    });
    await pass(600);
    await askAgain();
    await answer(1);
    expect(spoken().textContent).toBe(GONE);
  });

  it('goes in silence when nothing was being written', async () => {
    await open(mail('m1'));
    await press('Edit');
    await press('Cancel', 600);
    await askAgain();
    await answer(1);
    expect(screen.queryByTestId('approval-args')).toBeNull();
    expect(spoken().textContent).toBe('');
  });

  it('leaves the word of an answer given here', async () => {
    await open(mail('m1'));
    await press('Edit');
    await press('Save', 600);
    await press('Send');
    await answer(lists.length - 1);
    expect(screen.queryByTestId('approval-args')).toBeNull();
    expect(spoken().textContent).toBe('Sent');
  });

  it('makes room when a run starts in the thread', async () => {
    const view = await open(mail('m1'));
    await press('Edit');
    await askAgain();
    await answer(1);
    expect(spoken().classList.contains('sr-only')).toBe(false);
    view.rerender(thread(true));
    expect(spoken().classList.contains('sr-only')).toBe(true);
    view.rerender(thread(false));
    expect(spoken().classList.contains('sr-only')).toBe(true);
  });
});
