import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { act, fireEvent, render as renderBare, screen, waitFor } from '@testing-library/react';
import { useEffect, useState, type ReactElement, type ReactNode } from 'react';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import '../../i18n/i18n';
import type { DisplayChildReport } from '../displays/types';
import type { WorkerStreamHandlers } from './workerStream';
import { WorkerPane } from './WorkerPane';
import { useWatchWorker } from './workerWatchControls';
import { WorkerWatchProvider } from './WorkerWatchProvider';

// A tool row reads the tools' titles, so the pane needs the query client the cockpit gives it.
function render(ui: ReactElement) {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  return renderBare(ui, {
    wrapper: ({ children }: { readonly children: ReactNode }) => (
      <QueryClientProvider client={client}>{children}</QueryClientProvider>
    ),
  });
}

let handlers: WorkerStreamHandlers | undefined;
const close = vi.fn();
const openWorkerStream = vi.fn(
  (_conversationId: string, _childId: string, next: WorkerStreamHandlers) => {
    handlers = next;
    return { close };
  },
);

vi.mock('./workerStream', () => ({
  openWorkerStream: (...args: Parameters<typeof openWorkerStream>) => openWorkerStream(...args),
}));

const threadAWorkers: readonly DisplayChildReport[] = [
  { goal_index: 0, child_id: 'child-a', status: 'running', goal: 'Thread A work' },
];
const threadBWorkers: readonly DisplayChildReport[] = [
  { goal_index: 0, child_id: 'child-b', status: 'running', goal: 'Thread B work' },
];

function WorkerRegistration({
  registrationId,
  workers,
}: {
  readonly registrationId: string;
  readonly workers: readonly DisplayChildReport[];
}) {
  const { registerWorkers } = useWatchWorker();
  useEffect(
    () => registerWorkers(registrationId, workers),
    [registerWorkers, registrationId, workers],
  );
  return null;
}

function OwnedPaneProbe({ conversationId }: { readonly conversationId: string }) {
  const [open, setOpen] = useState(false);
  const { watchWorker } = useWatchWorker();
  const workers = conversationId === 'thread-a' ? threadAWorkers : threadBWorkers;
  return (
    <>
      <WorkerRegistration registrationId="owned-pane" workers={workers} />
      {open ? (
        <WorkerPane
          conversationId={conversationId}
          childId="child-a"
          onClose={() => {
            setOpen(false);
          }}
        />
      ) : (
        <button
          type="button"
          onClick={() => {
            watchWorker('child-a');
            setOpen(true);
          }}
        >
          Open child A
        </button>
      )}
    </>
  );
}

describe('WorkerPane', () => {
  beforeEach(() => {
    handlers = undefined;
    close.mockClear();
    openWorkerStream.mockClear();
  });

  it('shows connecting copy, exposes a literal 44px close target, and closes the stream', () => {
    const onClose = vi.fn();
    const view = render(<WorkerPane conversationId="conv-1" childId="child-1" onClose={onClose} />);

    expect(screen.getByText('Connecting to agent…')).toBeTruthy();
    const closeButton = screen.getByRole('button', { name: 'Close agent activity' });
    expect(closeButton.className).toContain('min-h-[44px]');
    expect(closeButton.className).toContain('min-w-[44px]');
    expect(view.container.querySelector('form')).toBeNull();

    fireEvent.click(closeButton);
    expect(onClose).toHaveBeenCalledTimes(1);
    view.unmount();
    expect(close).toHaveBeenCalledTimes(1);
  });

  it('replaces connecting copy with the report-artifact fallback on stream error', () => {
    render(<WorkerPane conversationId="conv-1" childId="child-1" onClose={vi.fn()} />);

    act(() => {
      handlers?.onError();
    });

    expect(screen.getByRole('alert').textContent).toContain('Check the report file');
    expect(screen.queryByText('Connecting to agent…')).toBeNull();
  });

  it('renders the reduced read-only message once the first part arrives', () => {
    render(<WorkerPane conversationId="conv-1" childId="child-1" onClose={vi.fn()} />);

    act(() => {
      handlers?.onMessages([
        {
          id: 'child-1',
          role: 'assistant',
          content: [{ type: 'text', text: 'Worker result' }],
          status: { type: 'complete', reason: 'stop' },
        },
      ]);
    });

    expect(screen.getByText('Worker result')).toBeTruthy();
    expect(screen.queryByText('Connecting to agent…')).toBeNull();
    expect(screen.queryByRole('textbox')).toBeNull();
  });

  it('shows streamed reasoning activity before a worker has any answer or tool result', () => {
    render(<WorkerPane conversationId="conv-1" childId="child-1" onClose={vi.fn()} />);
    act(() => {
      handlers?.onMessages([
        {
          id: 'child-1',
          role: 'assistant',
          content: [{ type: 'reasoning', text: 'Checking the inputs' }],
          status: { type: 'running' },
        },
      ]);
    });
    expect(screen.getByRole('button', { name: 'Show reasoning' })).toBeTruthy();
    expect(screen.queryByText('Connecting to agent…')).toBeNull();
  });

  it('updates existing message parts and appends the final answer after a paused attempt', async () => {
    render(<WorkerPane conversationId="conv-1" childId="child-1" onClose={vi.fn()} />);
    act(() => {
      handlers?.onMessages([
        {
          id: 'child-1',
          role: 'assistant',
          content: [{ type: 'text', text: 'Choose a number' }],
          status: { type: 'running' },
        },
      ]);
    });
    act(() => {
      handlers?.onMessages([
        {
          id: 'child-1',
          role: 'assistant',
          content: [
            { type: 'text', text: 'Choose a number' },
            {
              type: 'tool-call',
              toolCallId: 'calc',
              toolName: 'shell_exec',
              args: { command: 'python3 -c "print(9*11)"' },
              argsText: JSON.stringify({ command: 'python3 -c "print(9*11)"' }),
              result: '99',
            },
            { type: 'text', text: 'The result is 99.' },
          ],
          status: { type: 'complete', reason: 'stop' },
        },
      ]);
    });
    await waitFor(() => {
      expect(screen.getByText('The result is 99.')).toBeTruthy();
    });
    expect(screen.getByText('Choose a number')).toBeTruthy();
  });

  it('lets the scoped server reject an unavailable persisted child without rendering content', () => {
    const onClose = vi.fn();
    render(
      <WorkerWatchProvider conversationId="thread-b" onWatchWorker={vi.fn()} onViewReport={vi.fn()}>
        <WorkerRegistration registrationId="thread-b-card" workers={threadBWorkers} />
        <WorkerPane conversationId="thread-b" childId="child-a" onClose={onClose} />
      </WorkerWatchProvider>,
    );

    expect(openWorkerStream).toHaveBeenCalledWith('thread-b', 'child-a', expect.any(Object));
    act(() => {
      handlers?.onError();
    });
    expect(screen.getByRole('alert')).toBeTruthy();
    expect(screen.queryByText('Worker result')).toBeNull();
  });

  it('restores a worker without depending on its source card being mounted', async () => {
    const onClose = vi.fn();

    function DelayedRegistry() {
      const [ready, setReady] = useState(false);
      return (
        <>
          <button
            type="button"
            onClick={() => {
              setReady(true);
            }}
          >
            Hydrate workers
          </button>
          {ready ? (
            <WorkerRegistration registrationId="delayed-card" workers={threadAWorkers} />
          ) : null}
          <WorkerPane conversationId="thread-a" childId="child-a" onClose={onClose} />
        </>
      );
    }

    render(
      <WorkerWatchProvider conversationId="thread-a" onWatchWorker={vi.fn()} onViewReport={vi.fn()}>
        <DelayedRegistry />
      </WorkerWatchProvider>,
    );

    expect(openWorkerStream).toHaveBeenCalledWith('thread-a', 'child-a', expect.any(Object));
    expect(onClose).not.toHaveBeenCalled();

    fireEvent.click(screen.getByRole('button', { name: 'Hydrate workers' }));

    await waitFor(() => {
      expect(openWorkerStream).toHaveBeenCalledWith('thread-a', 'child-a', expect.any(Object));
    });
    expect(onClose).not.toHaveBeenCalled();
  });

  it('keeps a nested worker open after its parent transcript card unmounts', async () => {
    const onClose = vi.fn();
    const content = (registered: boolean) => (
      <WorkerWatchProvider conversationId="thread-a" onWatchWorker={vi.fn()} onViewReport={vi.fn()}>
        <WorkerRegistration registrationId="root-card" workers={threadBWorkers} />
        {registered ? (
          <WorkerRegistration registrationId="nested-card" workers={threadAWorkers} />
        ) : null}
        <WorkerPane conversationId="thread-a" childId="child-a" onClose={onClose} />
      </WorkerWatchProvider>
    );
    const view = render(content(true));
    view.rerender(content(false));
    act(() => {
      handlers?.onMessages([
        { role: 'assistant', content: [{ type: 'text', text: 'Nested result' }] },
      ]);
    });
    expect(onClose).not.toHaveBeenCalled();
    await waitFor(() => {
      expect(screen.getByText('Nested result')).toBeTruthy();
    });
  });

  it('closes child A without requesting it under thread B when the conversation changes', async () => {
    const view = render(
      <WorkerWatchProvider conversationId="thread-a" onWatchWorker={vi.fn()} onViewReport={vi.fn()}>
        <OwnedPaneProbe conversationId="thread-a" />
      </WorkerWatchProvider>,
    );

    fireEvent.click(screen.getByRole('button', { name: 'Open child A' }));
    expect(screen.getAllByText('child-a').length).toBeGreaterThan(0);
    expect(openWorkerStream).toHaveBeenCalledWith('thread-a', 'child-a', expect.any(Object));

    view.rerender(
      <WorkerWatchProvider conversationId="thread-b" onWatchWorker={vi.fn()} onViewReport={vi.fn()}>
        <OwnedPaneProbe conversationId="thread-b" />
      </WorkerWatchProvider>,
    );

    expect(screen.queryByText('child-a')).toBeNull();
    await waitFor(() => {
      expect(close).toHaveBeenCalledTimes(1);
      expect(screen.getByRole('button', { name: 'Open child A' })).toBeTruthy();
    });
    expect(openWorkerStream).toHaveBeenCalledTimes(1);
  });
});
