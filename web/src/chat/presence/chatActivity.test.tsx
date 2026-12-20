import { Profiler } from 'react';
import { render, screen } from '@testing-library/react';
import { describe, expect, it } from 'vitest';
import {
  IDLE_CHAT_ACTIVITY,
  useChatActivity,
  usePublishChatActivity,
  type ChatActivity,
} from './chatActivity';
import { ChatActivityProvider } from './ChatActivityProvider';

function Reader() {
  const activity = useChatActivity();
  return <output data-testid="activity">{JSON.stringify(activity)}</output>;
}

function Writer(props: ChatActivity) {
  usePublishChatActivity(props);
  return null;
}

const read = () => JSON.parse(screen.getByTestId('activity').textContent ?? '') as ChatActivity;
const RUNNING: ChatActivity = { ...IDLE_CHAT_ACTIVITY, threadId: 't1', running: true };

describe('ChatActivityProvider', () => {
  it('carries the chat’s signals to a reader outside it', () => {
    const { rerender } = render(
      <ChatActivityProvider>
        <Reader />
        <Writer {...RUNNING} />
      </ChatActivityProvider>,
    );
    expect(read()).toEqual(RUNNING);

    rerender(
      <ChatActivityProvider>
        <Reader />
        <Writer {...RUNNING} running={false} approvalPending />
      </ChatActivityProvider>,
    );
    expect(read()).toEqual({ ...RUNNING, running: false, approvalPending: true });
  });

  it('carries lastTurnParked to the reader', () => {
    render(
      <ChatActivityProvider>
        <Reader />
        <Writer {...RUNNING} running={false} lastTurnParked />
      </ChatActivityProvider>,
    );
    expect(read().lastTurnParked).toBe(true);
  });

  it('goes idle when the chat unmounts', () => {
    const { rerender } = render(
      <ChatActivityProvider>
        <Reader />
        <Writer {...RUNNING} />
      </ChatActivityProvider>,
    );
    rerender(
      <ChatActivityProvider>
        <Reader />
      </ChatActivityProvider>,
    );
    expect(read()).toEqual(IDLE_CHAT_ACTIVITY);
  });

  it('does not re-render the writer when it publishes', () => {
    const commits: string[] = [];
    render(
      <ChatActivityProvider>
        <Reader />
        <Profiler id="writer" onRender={(_, phase) => commits.push(phase)}>
          <Writer {...RUNNING} />
        </Profiler>
      </ChatActivityProvider>,
    );
    expect(read()).toEqual(RUNNING);
    expect(commits).toEqual(['mount']);
  });

  it('reads idle, and publishing is a no-op, outside a provider', () => {
    render(
      <>
        <Reader />
        <Writer {...RUNNING} />
      </>,
    );
    expect(read()).toEqual(IDLE_CHAT_ACTIVITY);
  });
});
