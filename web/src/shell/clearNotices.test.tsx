import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { act, renderHook, waitFor } from '@testing-library/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import type { ReactNode } from 'react';
import { APPROVALS_KEY, useApprovals } from '../approvals/useApprovals';
import { usePendingMessageDrafts } from '../approvals/usePendingMessageDrafts';
import { clearRunNotices, clearStaleNotices, useClearNotices } from './clearNotices';

const A = '0198c1d2-0000-7000-8000-000000000001';
const B = '0198c1d2-0000-7000-8000-000000000002';

let notices: { readonly tag: string; readonly close: ReturnType<typeof vi.fn> }[] = [];
let visibility: DocumentVisibilityState = 'visible';
let client: QueryClient;

/** Aura's worker, showing one notice for each tag. */
function shows(...tags: string[]) {
  notices = tags.map((tag) => ({ tag, close: vi.fn() }));
  worksWith({ getNotifications: vi.fn(() => Promise.resolve(notices)) });
}

function worksWith(worker: object | undefined) {
  const getRegistration = vi.fn(() => Promise.resolve(worker));
  Object.defineProperty(navigator, 'serviceWorker', {
    configurable: true,
    value: { getRegistration },
  });
  return getRegistration;
}

function closed() {
  return notices.filter((notice) => notice.close.mock.calls.length > 0).map((notice) => notice.tag);
}

type Read = () => Promise<Response>;

const rows =
  (body: unknown): Read =>
  () =>
    Promise.resolve(Response.json(body));

/** The two reads of what waits, each answered as given, empty otherwise. */
function server({ approvals = rows([]), drafts = rows([]) }: Record<string, Read> = {}) {
  const fetched = vi.fn((url: string) => (url === '/api/approvals' ? approvals() : drafts()));
  vi.stubGlobal('fetch', fetched);
  return fetched;
}

/** A read that answers when the test says so. */
function held() {
  let answer: (body: unknown) => void = () => undefined;
  const response = new Promise<Response>((resolve) => {
    answer = (body) => {
      resolve(Response.json(body));
    };
  });
  return {
    read: () => response,
    answer: (body: unknown) => {
      answer(body);
    },
  };
}

function turn(to: DocumentVisibilityState) {
  visibility = to;
  act(() => {
    document.dispatchEvent(new Event('visibilitychange'));
  });
}

function wrapper({ children }: { children: ReactNode }) {
  return <QueryClientProvider client={client}>{children}</QueryClientProvider>;
}

function mount(shown = '') {
  return renderHook(
    (open: string) => {
      useClearNotices(open);
    },
    {
      initialProps: shown,
      wrapper,
    },
  );
}

const settle = () => act(() => new Promise((resolve) => setTimeout(resolve, 20)));

beforeEach(() => {
  visibility = 'visible';
  notices = [];
  client = new QueryClient();
  vi.spyOn(document, 'visibilityState', 'get').mockImplementation(() => visibility);
});

afterEach(() => {
  client.clear();
  Reflect.deleteProperty(navigator, 'serviceWorker');
  vi.restoreAllMocks();
  vi.unstubAllGlobals();
});

describe('clearStaleNotices', () => {
  it('closes the cards that wait no more, and nothing else', async () => {
    shows(`waiting-${A}`, `waiting-${B}`, `run-${A}`, '', 'gofer-mail-7', 'waiting');
    await clearStaleNotices([B]);
    expect(closed()).toEqual([`waiting-${A}`]);
  });
});

describe('clearRunNotices', () => {
  it("closes a conversation's finished work and reminders, and no other", async () => {
    shows(`run-${A}`, `run-${A}-r1`, `run-${A}-r2`, `run-${A}0`, `run-${B}`, `waiting-${A}`, '');
    await clearRunNotices(A);
    expect(closed()).toEqual([`run-${A}`, `run-${A}-r1`, `run-${A}-r2`]);
  });

  it("asks Aura's own worker, not the mail client's", async () => {
    const getRegistration = worksWith(undefined);
    await clearRunNotices(A);
    expect(getRegistration).toHaveBeenCalledExactlyOnceWith('/');
  });

  it('does nothing in a browser that cannot list its notices', async () => {
    await expect(clearRunNotices(A)).resolves.toBeUndefined();
    worksWith({});
    await expect(clearRunNotices(A)).resolves.toBeUndefined();
  });
});

describe('useClearNotices', () => {
  it('closes a card answered elsewhere when Aura comes in front, and keeps the one waiting', async () => {
    visibility = 'hidden';
    shows(`waiting-${A}`, `waiting-${B}`);
    // What was read before the page was hidden still has both.
    client.setQueryData([APPROVALS_KEY], [{ conversation_id: A }, { conversation_id: B }]);
    const fetched = server({ approvals: rows([{ conversation_id: B }]) });
    mount();
    await settle();
    expect(fetched).not.toHaveBeenCalled();
    turn('visible');
    await waitFor(() => {
      expect(closed()).toEqual([`waiting-${A}`]);
    });
  });

  it('reads at the start of a page already in front, and counts a pending draft as waiting', async () => {
    shows(`waiting-${A}`, `waiting-${B}`);
    server({
      drafts: rows([
        { conversation_id: A, status: 'pending' },
        { conversation_id: B, status: 'expired' },
      ]),
    });
    mount();
    await waitFor(() => {
      expect(closed()).toEqual([`waiting-${B}`]);
    });
  });

  it.each(['approvals', 'drafts'])('closes nothing when the %s cannot be read', async (which) => {
    shows(`waiting-${A}`);
    const fetched = server({ [which]: () => Promise.resolve(new Response('', { status: 500 })) });
    mount();
    await settle();
    expect(fetched).toHaveBeenCalledTimes(2);
    expect(closed()).toEqual([]);
  });

  it('joins the reads the page has just started, asking each list once', async () => {
    shows(`waiting-${A}`);
    const fetched = server();
    renderHook(
      () => {
        useApprovals();
        usePendingMessageDrafts();
        useClearNotices('');
      },
      { wrapper },
    );
    await waitFor(() => {
      expect(closed()).toEqual([`waiting-${A}`]);
    });
    expect(fetched).toHaveBeenCalledTimes(2);
  });

  it('does not take a read begun before Aura came in front', async () => {
    visibility = 'hidden';
    shows(`waiting-${A}`);
    const before = held();
    const fetched = server({ approvals: before.read });
    // A poll the frozen page had started, from before the card was raised.
    void client
      .query({
        queryKey: [APPROVALS_KEY],
        queryFn: () => fetch('/api/approvals').then((res) => res.json() as Promise<unknown>),
      })
      // The hook gives it up.
      .catch(() => undefined);
    fetched.mockImplementation((url) =>
      rows(url === '/api/approvals' ? [{ conversation_id: A }] : [])(),
    );
    mount();
    turn('visible');
    before.answer([]);
    await settle();
    expect(fetched).toHaveBeenCalledTimes(3);
    expect(closed()).toEqual([]);
  });

  it('closes nothing by a read that was given up', async () => {
    shows(`waiting-${A}`);
    client.setQueryData([APPROVALS_KEY], [], { updatedAt: Date.now() - 60_000 });
    const fetched = server({ approvals: held().read });
    mount();
    await waitFor(() => {
      expect(fetched).toHaveBeenCalledTimes(2);
    });
    await act(() => client.cancelQueries({ queryKey: [APPROVALS_KEY] }));
    await settle();
    expect(closed()).toEqual([]);
  });

  it('closes nothing when the page is hidden again before the list is read', async () => {
    shows(`waiting-${A}`);
    const slow = held();
    server({ approvals: slow.read });
    mount();
    await settle();
    turn('hidden');
    slow.answer([]);
    await settle();
    expect(closed()).toEqual([]);
  });

  it('goes by the later read when Aura comes in front twice quickly', async () => {
    shows(`waiting-${A}`);
    const first = held();
    const second = held();
    const reads = [first, second];
    const fetched = server({ approvals: () => (reads.shift() ?? second).read() });
    mount();
    await waitFor(() => {
      expect(fetched).toHaveBeenCalledTimes(2);
    });
    turn('hidden');
    turn('visible');
    await waitFor(() => {
      expect(fetched).toHaveBeenCalledTimes(4);
    });
    first.answer([]);
    await settle();
    expect(closed()).toEqual([]);
    second.answer([]);
    await waitFor(() => {
      expect(closed()).toEqual([`waiting-${A}`]);
    });
  });

  it('closes the run notices of a conversation opened on a page in front', async () => {
    shows(`run-${A}`, `run-${A}-r1`, `run-${B}`);
    const page = mount();
    await settle();
    expect(closed()).toEqual([]);
    page.rerender(A);
    await waitFor(() => {
      expect(closed()).toEqual([`run-${A}`, `run-${A}-r1`]);
    });
  });

  it('keeps them while the page is hidden, and closes them when it comes in front', async () => {
    visibility = 'hidden';
    shows(`run-${A}`, `run-${B}`);
    const page = mount();
    page.rerender(A);
    await settle();
    expect(closed()).toEqual([]);
    turn('visible');
    await waitFor(() => {
      expect(closed()).toEqual([`run-${A}`]);
    });
  });

  it('closes what arrived for the open conversation while Aura was behind', async () => {
    shows();
    mount(A);
    await settle();
    turn('hidden');
    shows(`run-${A}-r1`);
    await settle();
    expect(closed()).toEqual([]);
    turn('visible');
    await waitFor(() => {
      expect(closed()).toEqual([`run-${A}-r1`]);
    });
  });

  it('reads nothing in a browser with no workers', async () => {
    const fetched = server();
    mount(A);
    await settle();
    expect(fetched).not.toHaveBeenCalled();
  });
});
