import { act, fireEvent, render, screen } from '@testing-library/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { useState, type ReactNode } from 'react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import '../../i18n/i18n';
import { ACTIVITY_KEY } from '../../activity/activityApi';
import type { ActivityRow } from '../../activity/activityApi';
import { snapshot } from '../../test/activityServer';
import { AURA_LOOPS } from '../avatar/loops';
import { AgentPresence } from './AgentPresence';
import { IDLE_CHAT_ACTIVITY, usePublishChatActivity, type ChatActivity } from './chatActivity';
import { ChatActivityProvider } from './ChatActivityProvider';
import { BEAT_MS } from './presenceState';
import { setAnimate } from '@/theme/animate';

function Chat(props: ChatActivity) {
  usePublishChatActivity(props);
  return null;
}

function job(status: NonNullable<ActivityRow['status']>, title = 'Tre mini PC'): ActivityRow {
  return { at: '2026-12-20T08:00:00Z', kind: 'job', id: `f-${title}`, title, status };
}

/** The presence reads the panel's own query: the snapshot is put where that query keeps it. */
function Jobs({
  rows = [],
  children,
}: {
  readonly rows?: readonly ActivityRow[];
  readonly children: ReactNode;
}) {
  const [client] = useState(
    () => new QueryClient({ defaultOptions: { queries: { staleTime: Infinity } } }),
  );
  const base = snapshot();
  client.setQueryData([ACTIVITY_KEY], {
    ...base,
    days: [{ ...base.days[0], rows }, base.days[1]],
  });
  return <QueryClientProvider client={client}>{children}</QueryClientProvider>;
}

function view(activity: Partial<ChatActivity>, rows: readonly ActivityRow[] = []) {
  return (
    <Jobs rows={rows}>
      <ChatActivityProvider>
        <AgentPresence />
        <Chat {...IDLE_CHAT_ACTIVITY} threadId="t1" runThreadId="t1" {...activity} />
      </ChatActivityProvider>
    </Jobs>
  );
}

const presence = () => screen.getByTestId('agent-presence');
const line = () => screen.getByRole('status').textContent;
const poster = () =>
  document.querySelector('.aura-loop video[data-front="true"]')?.getAttribute('poster');

describe('AgentPresence', () => {
  beforeEach(() => {
    vi.useFakeTimers();
    // The query polls: an answer that never comes leaves the seeded snapshot as it is.
    vi.stubGlobal(
      'fetch',
      vi.fn(() => new Promise<Response>(() => undefined)),
    );
    vi.spyOn(HTMLMediaElement.prototype, 'play').mockResolvedValue(undefined);
    vi.spyOn(HTMLMediaElement.prototype, 'pause').mockImplementation(() => undefined);
  });
  afterEach(() => {
    localStorage.removeItem('aura.animate');
    vi.useRealTimers();
    vi.restoreAllMocks();
    vi.unstubAllGlobals();
  });

  it('idle status says Available and shows the name', () => {
    render(view({}));
    expect(presence().dataset.state).toBe('idle');
    expect(line()).toBe('Available');
    expect(screen.getByRole('status').className).toContain('sr-only');
    const name = screen.getByText('Aura');
    expect(name.getAttribute('aria-hidden')).toBe('true');
  });

  it('says the idle state in words where the name is already written above', () => {
    render(
      <Jobs>
        <ChatActivityProvider>
          <AgentPresence variant="panel" titled />
        </ChatActivityProvider>
      </Jobs>,
    );
    expect(line()).toBe('Available');
    expect(screen.getByRole('status').className).not.toContain('sr-only');
    expect(screen.queryByText('Aura', { selector: 'span' })).toBeNull();
  });

  it('stills the disc when the animations of Aura are off', () => {
    const { rerender } = render(view({}));
    expect(document.querySelector('.aura-loop video[src]')).not.toBeNull();
    act(() => {
      setAnimate(false);
    });
    expect(document.querySelector('.aura-loop video[src]')).toBeNull();
    expect(poster()).toBe(AURA_LOOPS.idle.poster);
    rerender(view({ running: true }));
    expect(document.querySelector('.aura-loop video[src]')).toBeNull();
    act(() => {
      setAnimate(true);
    });
    expect(document.querySelector('.aura-loop video[src]')).not.toBeNull();
  });

  it('renders the 3D loop of the state', () => {
    const { rerender } = render(view({}));
    expect(poster()).toBe(AURA_LOOPS.idle.poster);
    rerender(view({ approvalPending: true }));
    expect(presence().dataset.state).toBe('awaiting-approval');
    expect(
      [...document.querySelectorAll('.aura-loop video')].map((v) => v.getAttribute('poster')),
    ).toContain(AURA_LOOPS['awaiting-approval'].poster);
    expect(screen.queryByText('Aura')).toBeNull();
  });

  it('counts the seconds while working, out of the live region', () => {
    render(view({ running: true }));
    expect(line()).toBe('Working…');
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
    expect(line()).toBe(words);
    expect(screen.queryByTestId('presence-elapsed')).toBeNull();
  });

  it('beats done when the run ends, then is available again', () => {
    const { rerender } = render(view({ running: true }));
    rerender(view({ running: false }));
    expect(line()).toBe('Done');
    act(() => {
      vi.advanceTimersByTime(BEAT_MS);
    });
    expect(line()).toBe('Available');
  });

  it('beats the error when the run’s last turn failed', () => {
    const { rerender } = render(view({ running: true }));
    rerender(view({ running: false, lastTurnFailed: true }));
    expect(line()).toBe('Something went wrong');
  });

  it('does not say done over an approval the run parked on', () => {
    const { rerender } = render(view({ running: true }));
    rerender(view({ running: false, approvalPending: true }));
    expect(line()).toBe('Waiting for your approval');
  });

  it('says the title of the one unfinished job, and how many when there are more', () => {
    const { rerender } = render(view({}, [job('running')]));
    expect(presence().dataset.state).toBe('working');
    expect(line()).toBe('Tre mini PC');
    expect(screen.queryByTestId('presence-elapsed')).toBeNull();
    rerender(view({}, [job('waiting')]));
    expect(presence().dataset.state).toBe('working');
    expect(line()).toBe('Tre mini PC');
    rerender(view({}, [job('running'), job('done', 'Vecchio'), job('waiting', 'Prezzi')]));
    expect(line()).toBe('2 jobs running');
    rerender(view({}, [job('done'), job('failed'), job('stopped')]));
    expect(line()).toBe('Available');
  });

  it('keeps today’s words while an answer runs, a card waits or an answer just ended', () => {
    const rows = [job('waiting')];
    const { rerender } = render(view({ running: true }, rows));
    expect(line()).toBe('Working…');
    rerender(view({ approvalPending: true }, rows));
    expect(line()).toBe('Waiting for your approval');
    rerender(view({ questionPending: true }, rows));
    expect(line()).toBe('Waiting for your answer');
    rerender(view({ running: true }, rows));
    rerender(view({}, rows));
    expect(line()).toBe('Done');
    act(() => {
      vi.advanceTimersByTime(BEAT_MS);
    });
    expect(line()).toBe('Tre mini PC');
  });

  it('says the job’s title to assistive tech on the phone bar too', () => {
    render(
      <Jobs rows={[job('running')]}>
        <ChatActivityProvider>
          <AgentPresence variant="bar" label="Aura" />
        </ChatActivityProvider>
      </Jobs>,
    );
    expect(line()).toBe('Tre mini PC');
  });

  it('is a button only with both activity props', () => {
    const { rerender } = render(view({}));
    expect(screen.queryByRole('button')).toBeNull();
    const toggle = vi.fn();
    rerender(
      <Jobs>
        <ChatActivityProvider>
          <AgentPresence activityActive={false} onActivityToggle={toggle} />
        </ChatActivityProvider>
      </Jobs>,
    );
    const button = screen.getByRole('button', { name: 'Activity' });
    expect(button.getAttribute('aria-pressed')).toBe('false');
    fireEvent.click(button);
    expect(toggle).toHaveBeenCalledTimes(1);
    rerender(
      <Jobs>
        <ChatActivityProvider>
          <AgentPresence activityActive />
        </ChatActivityProvider>
      </Jobs>,
    );
    expect(screen.queryByRole('button')).toBeNull();
  });

  it('is the controls variant unless the panel asks for its own', () => {
    const { rerender } = render(view({}));
    expect(presence().dataset.variant).toBe('controls');
    rerender(
      <Jobs>
        <ChatActivityProvider>
          <AgentPresence variant="panel" />
        </ChatActivityProvider>
      </Jobs>,
    );
    expect(presence().dataset.variant).toBe('panel');
  });

  it('keeps the 3D disc out of the accessibility tree', () => {
    render(view({}));
    expect(document.querySelector('.aura-loop')?.getAttribute('aria-hidden')).toBe('true');
  });
});
