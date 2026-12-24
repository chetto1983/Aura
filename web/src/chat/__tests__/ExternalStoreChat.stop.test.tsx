import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import {
  act,
  fireEvent,
  render,
  renderHook,
  screen,
  waitFor,
  within,
} from '@testing-library/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import i18n from '../../i18n/i18n';
import type { Approval } from '../../approvals/useApprovals';
import { ExternalStoreChat } from '../ExternalStoreChat';
import { useStop } from '../ExternalStoreChat_stop';
import { readUnsent } from '../unsentText';
import { renderChat, row } from './approvalChatHarness';
import { sendPrompt } from './chatTestHarness';
import {
  answer,
  composer,
  deferred,
  openRun,
  refused,
  serve,
  settle,
  silent,
  STOP,
  stopButton,
  stopName,
  stopped,
  STOPPED,
} from './stopChatHarness';

// Stop on a conversation that goes on from an approval (spec 2026-12-24, "Stop after Invia"): the
// page asks the server to stop the conversation, after the answer's reply and never beside it.

const ANSWERED = '/api/approvals/token-1/resolve';
const failedWords = () => i18n.t('chat.stop.failed');

beforeEach(async () => {
  await i18n.changeLanguage('en');
  vi.stubGlobal('CSS', { escape: (value: string) => value });
  vi.spyOn(console, 'error').mockImplementation(() => undefined);
});
afterEach(() => {
  localStorage.clear();
  vi.unstubAllGlobals();
  vi.restoreAllMocks();
});

describe('Stop while the answer is on its way', () => {
  it('waits for the reply, goes out at once after it, and no run starts', async () => {
    const reply = deferred<undefined>();
    const { posted, stopRequests } = serve({ reply: () => reply.promise });
    renderChat(<ExternalStoreChat threadId="c-1" />);

    await answer();
    const stop = await stopButton();
    expect(stop.disabled).toBe(false);
    fireEvent.click(stop);
    await settle();
    expect(stopRequests).toHaveLength(0);
    expect((await stopButton()).disabled).toBe(true);

    reply.settle(undefined);
    expect(await screen.findByText(STOPPED)).toBeInTheDocument();
    await settle();
    expect(posted).toEqual([ANSWERED, 'replied', STOP]);
    expect(stopRequests[0]).toMatchObject({ method: 'POST', keepalive: true });
    expect(screen.queryByText(failedWords())).toBeNull();
    expect(composer().disabled).toBe(false);
  });

  it('goes out also when the reply is lost: the answer can have been taken', async () => {
    const reply = deferred<undefined>();
    const { posted } = serve({ reply: () => reply.promise });
    renderChat(<ExternalStoreChat threadId="c-1" />);

    await answer();
    fireEvent.click(await stopButton());
    reply.fail(new TypeError('Failed to fetch'));

    await waitFor(() => {
      expect(posted).toEqual([ANSWERED, STOP]);
    });
  });

  it('stops the thread it was pressed on, also when another one is open by then', async () => {
    const reply = deferred<undefined>();
    const { posted } = serve({ reply: () => reply.promise });
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    const chat = (threadId: string) => (
      <QueryClientProvider client={client}>
        <ExternalStoreChat threadId={threadId} />
      </QueryClientProvider>
    );
    const view = render(chat('c-1'));

    await answer();
    fireEvent.click(await stopButton());
    view.rerender(chat('c-2'));
    await waitFor(() => {
      expect(screen.queryByRole('button', { name: stopName() })).toBeNull();
    });
    reply.settle(undefined);

    await waitFor(() => {
      expect(posted.at(-1)).toBe(STOP);
    });
    await settle();
    expect(posted.filter((url) => url.endsWith('/stop'))).toEqual([STOP]);
    expect(screen.queryByText(STOPPED)).toBeNull();
  });

  it('leaves alone the run of a thread opened meanwhile', async () => {
    const reply = deferred<undefined>();
    const { posted } = serve({ reply: () => reply.promise, run: openRun });
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    const chat = (threadId: string) => (
      <QueryClientProvider client={client}>
        <ExternalStoreChat threadId={threadId} />
      </QueryClientProvider>
    );
    const view = render(chat('c-1'));
    await answer();
    fireEvent.click(await stopButton());
    view.rerender(chat('c-2'));
    await waitFor(() => {
      expect(composer().disabled).toBe(false);
    });
    sendPrompt('something else');
    expect((await stopButton()).disabled).toBe(false);
    reply.settle(undefined);
    await waitFor(() => {
      expect(posted.at(-1)).toBe(STOP);
    });
    await settle();
    expect((await stopButton()).disabled).toBe(false);
    expect(posted.some((url) => url.endsWith('/cancel'))).toBe(false);
  });

  it('a page closed after the answer posts nothing more, as before', async () => {
    const reply = deferred<undefined>();
    const { posted } = serve({ reply: () => reply.promise });
    const view = renderChat(<ExternalStoreChat threadId="c-1" />);
    await answer();
    view.unmount();
    reply.settle(undefined);
    await settle();
    expect(posted.filter((url) => url.endsWith('/stop'))).toEqual([]);
  });
});

describe('the answers Stop waits for', () => {
  function setup(script: Parameters<typeof serve>[0] = {}) {
    const foldResumeRun = vi.fn(() => Promise.resolve());
    const { posted, stopRequests } = serve(script);
    const abortRef: { current: AbortController | null } = { current: null };
    const cards = { stopping: vi.fn(), stopped: vi.fn() };
    const { result } = renderHook(() =>
      useStop({
        threadId: 'c-1',
        abortRef,
        activeRunIdRef: { current: null },
        goesOnRef: { current: null },
        usageThreadRef: { current: 'c-1' },
        setMessages: vi.fn(),
        foldResumeRun,
        afterAnswer: () => Promise.resolve(),
        invalidateRuntimeReads: vi.fn(),
      }),
    );
    const goOn = () => result.current.goOn('c-1');
    const answers = () =>
      result.current.follow({
        onResolutionStarted: () => true,
        onResolutionFailed: () => undefined,
        onResolved: goOn,
      });
    const attempt = (token: string) => ({
      approval: row(token, 'Yes?'),
      action: 'accept' as const,
      attemptId: token,
    });
    const start = (token: string) => {
      act(() => void answers().onResolutionStarted(attempt(token)));
    };
    const reply = (token: string) =>
      act(async () => {
        await answers().onResolved({ ...attempt(token), outcome: 'continue' });
        await settle(10);
      });
    const fail = (token: string) =>
      act(async () => {
        await answers().onResolutionFailed(attempt(token));
        await settle(10);
      });
    const pressStop = () => {
      act(() => {
        result.current.press(cards);
      });
    };
    return { result, posted, stopRequests, abortRef, foldResumeRun, start, reply, fail, pressStop };
  }

  it('are all of them, one given after the press and a failed one too', async () => {
    const { posted, foldResumeRun, start, reply, fail, pressStop } = setup();
    start('one');
    pressStop();
    start('two');
    await reply('one');
    expect(posted).toEqual([]);
    await fail('two');
    expect(posted).toEqual([STOP]);
    expect(foldResumeRun).not.toHaveBeenCalled();
  });

  it('do not hold the answer given once the Stop is done', async () => {
    const { result, posted, foldResumeRun, start, reply, pressStop } = setup();
    start('one');
    pressStop();
    await reply('one');
    expect(posted).toEqual([STOP]);
    expect(result.current.state).toMatchObject({ going: 0, request: 'stopped' });
    start('two');
    await reply('two');
    expect(foldResumeRun).toHaveBeenCalledOnce();
  });

  it.each([
    ['a message', 'message'],
    ['another answer', 'answer'],
  ])('are not asked about again once the person has sent %s', async (_name, sent) => {
    const { result, stopRequests, abortRef, start, reply, pressStop } = setup({
      stops: [refused(409)],
    });
    start('one');
    pressStop();
    await reply('one');
    expect(stopRequests).toHaveLength(1);
    if (sent === 'message') abortRef.current = new AbortController();
    else start('two');
    await act(() => settle(1200));
    expect(stopRequests).toHaveLength(1);
    expect(result.current.state.request).toBe('failed');
  });

  it('are none when nothing goes on: a press asks nothing', async () => {
    const { posted, pressStop } = setup();
    pressStop();
    await settle();
    expect(posted).toEqual([]);
  });
});

describe('Stop on the run that goes on from the answer', () => {
  it.each([
    ['before it says its id', silent],
    ['once it has said its id', openRun],
  ])('%s: stops the conversation once and reads the thread again', async (_name, run) => {
    const { posted } = serve({ run });
    renderChat(<ExternalStoreChat threadId="c-1" />);

    await answer();
    await waitFor(() => {
      expect(posted).toContain('/agent/run');
    });
    await settle();
    const stop = await stopButton();
    fireEvent.click(stop);
    fireEvent.click(stop);

    expect(await screen.findByText(STOPPED)).toBeInTheDocument();
    await settle();
    expect(posted).toEqual([ANSWERED, 'replied', '/agent/run', STOP]);
    expect(screen.queryByRole('button', { name: stopName() })).toBeNull();
  });

  it('stops a live run attached after a reload the same way', async () => {
    const { posted } = serve({ rows: [], live: true });
    renderChat(<ExternalStoreChat threadId="c-1" />);

    fireEvent.click(await stopButton());

    expect(await screen.findByText(STOPPED)).toBeInTheDocument();
    expect(posted).toEqual([STOP]);
  });
});

it('a live run that was stopped is not attached again while the server still lists it', async () => {
  const { posted } = serve({ rows: [], live: 'always' });
  renderChat(<ExternalStoreChat threadId="c-1" />);
  fireEvent.click(await stopButton());
  expect(await screen.findByText(STOPPED)).toBeInTheDocument();
  await settle(200);
  expect(posted).toEqual([STOP]);
  expect(screen.queryByRole('button', { name: stopName() })).toBeNull();
});

describe('Stop that does not go through', () => {
  it('shows an attached run again, with Stop', async () => {
    serve({ rows: [], live: 'always', stops: [refused(404)] });
    renderChat(<ExternalStoreChat threadId="c-1" />);
    fireEvent.click(await stopButton());
    expect(await screen.findByText(/Stop did not go through/)).toBeInTheDocument();
    expect((await stopButton()).disabled).toBe(false);
  });

  it.each([
    ['a busy conversation', refused(409)],
    ['a failed close', refused(500)],
    ['no network', () => Promise.reject(new TypeError('Failed to fetch'))],
  ])('%s: asks once more, with a new key, and all is well', async (_name, first) => {
    const { stopRequests } = serve({ run: silent, stops: [first, stopped] });
    renderChat(<ExternalStoreChat threadId="c-1" />);
    await answer();
    fireEvent.click(await stopButton());

    await waitFor(
      () => {
        expect(stopRequests).toHaveLength(2);
        expect(screen.getByText(STOPPED)).toBeInTheDocument();
      },
      { timeout: 4000 },
    );
    const keys = stopRequests.map((init) => new Headers(init.headers).get('Idempotency-Key'));
    expect(keys[0]).toMatch(/^[0-9a-f-]{36}$/);
    expect(keys[1]).toMatch(/^[0-9a-f-]{36}$/);
    expect(keys[0]).not.toBe(keys[1]);
    expect(screen.queryByText(failedWords())).toBeNull();
  });

  it.each([
    ['en', 'Stop did not go through', 'Stop again'],
    ['it', 'Lo stop non è riuscito', 'Ferma di nuovo'],
  ])('twice: says so in %s, and can be asked again', async (language, words, again) => {
    await i18n.changeLanguage(language);
    const { stopRequests } = serve({ run: silent, stops: [refused(409), refused(409), stopped] });
    renderChat(<ExternalStoreChat threadId="c-1" />);
    await answer();
    fireEvent.click(await stopButton());

    const notice = await screen.findByText(words, { exact: false }, { timeout: 4000 });
    expect(notice.closest('[role="alert"]')).not.toBeNull();
    expect(stopRequests).toHaveLength(2);
    expect(await screen.findByText(STOPPED)).toBeInTheDocument();
    // The composer sends again: only the notice still offers Stop.
    expect(screen.queryByRole('button', { name: stopName() })).toBeNull();

    fireEvent.click(screen.getByRole('button', { name: again }));
    await waitFor(() => {
      expect(stopRequests).toHaveLength(3);
      expect(screen.queryByText(words, { exact: false })).toBeNull();
    });
  });

  it('does not ask twice about a conversation that is not there', async () => {
    const { stopRequests } = serve({ run: silent, stops: [refused(404)] });
    renderChat(<ExternalStoreChat threadId="c-1" />);
    await answer();
    fireEvent.click(await stopButton());
    expect(await screen.findByText(/Stop did not go through/)).toBeInTheDocument();
    await settle(1200);
    expect(stopRequests).toHaveLength(1);
  });

  it('gives back a message sent while it waits, when the server is busy', async () => {
    const stop = deferred<Response>();
    let runs = 0;
    const { posted } = serve({
      run: (init) => {
        runs += 1;
        return runs === 1 ? silent(init) : refused(409)();
      },
      stops: [() => stop.promise],
    });
    renderChat(<ExternalStoreChat threadId="c-1" />);
    await answer();
    await waitFor(() => {
      expect(runs).toBe(1);
    });
    fireEvent.click(await stopButton());
    await waitFor(() => {
      expect(posted.at(-1)).toBe(STOP);
      expect(composer().disabled).toBe(false);
    });
    sendPrompt('And the totals');
    await waitFor(() => {
      expect(runs).toBe(2);
      expect(readUnsent('c-1')).toBe('And the totals');
    });
    stop.settle(stopped());
    expect(await screen.findByText(STOPPED)).toBeInTheDocument();
    expect(readUnsent('c-1')).toBe('And the totals');
  });
});

describe('Stop on a message', () => {
  const send = async () => {
    renderChat(<ExternalStoreChat threadId="c-1" />);
    await screen.findByText('Send it');
    sendPrompt('long task');
    await settle();
    fireEvent.click(await stopButton());
  };

  it('cancels its run by the id, and does not stop the conversation', async () => {
    const { posted } = serve({ rows: [], run: openRun });
    await send();
    await settle();
    expect(posted).toEqual(['/agent/run', '/agent/runs/run-7/cancel']);
  });

  it('says that it did not go through when the cancel fails', async () => {
    serve({ rows: [], run: openRun, cancel: refused(500) });
    await send();
    expect(await screen.findByText(/Stop did not go through/)).toBeInTheDocument();
  });

  it('forgets a Stop that failed once the next message is sent', async () => {
    serve({ rows: [], run: openRun, cancel: refused(500) });
    await send();
    expect(await screen.findByText(/Stop did not go through/)).toBeInTheDocument();
    sendPrompt('something else');
    await waitFor(() => {
      expect(screen.queryByText(/Stop did not go through/)).toBeNull();
    });
  });

  it('only lets go of one still on its way, as before', async () => {
    const { posted } = serve({ rows: [], run: silent });
    await send();
    await settle();
    expect(posted).toEqual(['/agent/run']);
  });
});

describe('Stop with another card still waiting', () => {
  const card = (token: string): Approval => ({
    ...row(token, `Approve ${token}?`),
    kind: 'approval',
    tool_call_id: token,
  });

  it('takes back what was approved, and the other can still be decided', async () => {
    const { posted } = serve({ rows: [card('a'), card('b')] });
    renderChat(<ExternalStoreChat threadId="c-1" />);
    await screen.findByText('0 of 2');
    // Nothing is approved yet, so there is nothing to hold.
    expect(screen.queryByRole('button', { name: stopName() })).toBeNull();

    await answer();
    await screen.findByText('1 of 2');
    await settle();
    fireEvent.click(await stopButton());

    await waitFor(() => {
      const cards = within(screen.getByTestId('thread-approvals'));
      expect(cards.getByText('Cancelled')).toBeInTheDocument();
      expect(screen.queryByRole('button', { name: stopName() })).toBeNull();
    });
    expect(posted.at(-1)).toBe(STOP);

    await answer();
    await waitFor(() => {
      expect(posted.at(-1)).toBe('/agent/run');
    });
  });
});
