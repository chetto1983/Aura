import { act, render, screen } from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import '../../i18n/i18n';
import type { DisplayChildReport } from '../displays/types';
import { WorkerWatchContext, type WorkerWatchController } from '../workers/workerWatchControls';
import { AgentPresence } from './AgentPresence';
import { IDLE_CHAT_ACTIVITY, usePublishChatActivity, type ChatActivity } from './chatActivity';
import { ChatActivityProvider } from './ChatActivityProvider';
import { BEAT_MS } from './presenceState';

function Chat(props: ChatActivity) {
  usePublishChatActivity(props);
  return null;
}

function worker(status: DisplayChildReport['status']): DisplayChildReport {
  return { child_id: `w-${status}`, status } as DisplayChildReport;
}

function controller(workers: readonly DisplayChildReport[]): WorkerWatchController {
  return {
    workers,
    statuses: new Map(),
    registerWorkers: () => () => undefined,
    watchWorker: () => undefined,
    viewReport: () => undefined,
  };
}

function view(activity: Partial<ChatActivity>, workers: readonly DisplayChildReport[] = []) {
  return (
    <WorkerWatchContext.Provider value={controller(workers)}>
      <ChatActivityProvider>
        <AgentPresence />
        <Chat {...IDLE_CHAT_ACTIVITY} threadId="t1" runThreadId="t1" {...activity} />
      </ChatActivityProvider>
    </WorkerWatchContext.Provider>
  );
}

const presence = () => screen.getByTestId('agent-presence');
const line = () => screen.getByRole('status').textContent;
const pose = () => screen.getByTestId('aura-avatar').dataset.pose;

describe('AgentPresence', () => {
  beforeEach(() => {
    vi.useFakeTimers();
  });
  afterEach(() => {
    vi.useRealTimers();
  });

  it('shows Aura available, in the idle pose, when nothing runs', () => {
    render(view({}));
    expect(presence().dataset.state).toBe('idle');
    expect(pose()).toBe('idle');
    expect(line()).toBe('Available');
    expect(screen.getByText('Aura')).toBeTruthy();
  });

  it('counts the seconds while working, out of the live region', () => {
    render(view({ running: true }));
    expect(line()).toBe('Working…');
    expect(pose()).toBe('working');
    act(() => {
      vi.advanceTimersByTime(3000);
    });
    const elapsed = screen.getByTestId('presence-elapsed');
    expect(elapsed.getAttribute('aria-hidden')).toBe('true');
    expect(elapsed.textContent).toMatch(/3/);
    expect(screen.getByRole('status').contains(elapsed)).toBe(false);
  });

  it('keeps counting the run through a question it asks', () => {
    const { rerender } = render(view({ running: true }));
    act(() => {
      vi.advanceTimersByTime(3000);
    });
    rerender(view({ running: true, questionPending: true }));
    expect(screen.queryByTestId('presence-elapsed')).toBeNull();
    act(() => {
      vi.advanceTimersByTime(2000);
    });
    rerender(view({ running: true }));
    expect(screen.getByTestId('presence-elapsed').textContent).toMatch(/5/);
  });

  it.each<[string, Partial<ChatActivity>, string, string]>([
    ['an approval', { approvalPending: true }, 'awaiting-approval', 'Waiting for your approval'],
    [
      'a question',
      { running: true, questionPending: true },
      'needs-input',
      'Waiting for your answer',
    ],
  ])('waits on the operator for %s', (_, activity, state, words) => {
    render(view(activity));
    expect(presence().dataset.state).toBe(state);
    expect(pose()).toBe(state);
    expect(line()).toBe(words);
    expect(screen.queryByTestId('presence-elapsed')).toBeNull();
  });

  it('beats done when the run ends, then is available again', () => {
    const { rerender } = render(view({ running: true }));
    rerender(view({ running: false }));
    expect(line()).toBe('Done');
    expect(pose()).toBe('success');
    act(() => {
      vi.advanceTimersByTime(BEAT_MS);
    });
    expect(line()).toBe('Available');
  });

  it('beats the error when the run’s last turn failed', () => {
    const { rerender } = render(view({ running: true }));
    rerender(view({ running: false, lastTurnFailed: true }));
    expect(line()).toBe('Something went wrong');
    expect(pose()).toBe('error');
  });

  it('does not say done over an approval the run parked on', () => {
    const { rerender } = render(view({ running: true }));
    rerender(view({ running: false, approvalPending: true }));
    expect(line()).toBe('Waiting for your approval');
  });

  it('follows the team while the chat itself is idle', () => {
    const { rerender } = render(view({}, [worker('running')]));
    expect(line()).toBe('Working…');
    rerender(view({}, [worker('running'), worker('needs_user_input')]));
    expect(line()).toBe('Waiting for your answer');
    rerender(view({}, [worker('queued')]));
    expect(line()).toBe('A task is queued');
    rerender(view({}, [worker('ok')]));
    expect(line()).toBe('Available');
  });

  it('keeps the face out of the accessibility tree', () => {
    render(view({}));
    expect(screen.getByTestId('aura-avatar').getAttribute('aria-hidden')).toBe('true');
    expect(screen.getByTestId('aura-avatar').dataset.crop).toBe('head');
  });
});
