import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { act, render, screen } from '@testing-library/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { AwayChatActivity } from './AwayChatActivity';
import { useChatActivity } from './chatActivity';
import { ChatActivityProvider } from './ChatActivityProvider';

const server = { status: 200, liveRunId: '', reads: 0 };

beforeEach(() => {
  vi.useFakeTimers();
  Object.assign(server, { status: 200, liveRunId: '', reads: 0 });
  vi.stubGlobal(
    'fetch',
    vi.fn(() => {
      server.reads += 1;
      const body = { ID: 'c1', ...(server.liveRunId ? { live_run_id: server.liveRunId } : {}) };
      return Promise.resolve(new Response(JSON.stringify(body), { status: server.status }));
    }),
  );
});

afterEach(() => {
  vi.useRealTimers();
  vi.unstubAllGlobals();
});

function Running() {
  return <output>{useChatActivity().running ? 'working' : 'idle'}</output>;
}

async function mount() {
  render(
    <QueryClientProvider client={new QueryClient()}>
      <ChatActivityProvider>
        <AwayChatActivity conversationId="c1" />
        <Running />
      </ChatActivityProvider>
    </QueryClientProvider>,
  );
  await wait(0);
}

// The extra 10 ms let the query's answer reach the screen.
const wait = (ms: number) => act(() => vi.advanceTimersByTimeAsync(ms + 10));
const said = () => screen.getByRole('status').textContent;

describe('AwayChatActivity', () => {
  it('finds a run that was not registered yet when the chat was left', async () => {
    await mount();
    expect(said()).toBe('idle');
    server.liveRunId = 'r1';
    await wait(3000);
    expect(said()).toBe('working');
  });

  it('reads an idle conversation twice and stops', async () => {
    await mount();
    await wait(60_000);
    expect(server.reads).toBe(2);
  });

  it('says idle and stops asking once the conversation is gone', async () => {
    server.liveRunId = 'r1';
    await mount();
    expect(said()).toBe('working');
    server.status = 404;
    await wait(2000);
    expect(said()).toBe('idle');
    await wait(2000);
    const reads = server.reads;
    await wait(60_000);
    expect(server.reads).toBe(reads);
  });

  it('keeps asking through a failure that is not final', async () => {
    server.liveRunId = 'r1';
    await mount();
    server.status = 502;
    await wait(10_000);
    expect(said()).toBe('idle');
    server.status = 200;
    await wait(2000);
    expect(said()).toBe('working');
  });
});
