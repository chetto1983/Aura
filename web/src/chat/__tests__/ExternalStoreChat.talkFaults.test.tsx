import { act, render, screen, waitFor, within } from '@testing-library/react';
import { afterEach, describe, expect, it, vi } from 'vitest';
import '../../i18n/i18n';
import { ExternalStoreChat } from '../ExternalStoreChat';
import { InterruptedRoundNotice } from '../InterruptedRoundNotice';
import {
  jsonResponse,
  messagesSnapshotResponse,
  renderChatWithClient,
  sendPrompt,
} from './chatTestHarness';

// Small faults seen live on the lab VM (2026-12-27 and 28), each in a chat as the person had it.

type Rows = readonly Record<string, unknown>[];

const conversation = (more: Record<string, unknown> = {}): Record<string, unknown> => ({
  ID: 'conv-1',
  Title: 'T',
  TitleSet: true,
  CreatedAt: '2026-12-27T09:00:00Z',
  ...more,
});

/** A run's stream the test writes into as it goes. */
function heldStream() {
  const encoder = new TextEncoder();
  let writer: ReadableStreamDefaultController<Uint8Array> | undefined;
  const response = new Response(
    new ReadableStream<Uint8Array>({
      start(controller) {
        writer = controller;
      },
    }),
    { status: 200, headers: { 'Content-Type': 'text/event-stream' } },
  );
  let id = 0;
  return {
    response,
    close: () =>
      act(async () => {
        writer?.close();
        await new Promise((resolve) => setTimeout(resolve, 20));
      }),
    send: async (...frames: Rows) => {
      await act(async () => {
        for (const frame of frames) {
          id += 1;
          writer?.enqueue(encoder.encode(`id: ${String(id)}\ndata: ${JSON.stringify(frame)}\n\n`));
        }
        await new Promise((resolve) => setTimeout(resolve, 20));
      });
    },
  };
}

function serve(messages: Rows, record = conversation(), run?: Response) {
  vi.stubGlobal(
    'fetch',
    vi.fn((url: string) => {
      if (url.startsWith('/threads/')) return Promise.resolve(messagesSnapshotResponse(messages));
      if (url === '/api/conversations/conv-1') return Promise.resolve(jsonResponse(record));
      if (url === '/agent/runs/run-7/events' && run !== undefined) return Promise.resolve(run);
      if (url === '/agent/runs/run-7/steer')
        return Promise.resolve(new Response(null, { status: 202 }));
      return Promise.resolve(jsonResponse([]));
    }),
  );
}

const show = () => renderChatWithClient(<ExternalStoreChat threadId="conv-1" />);

/** A chat whose run the page attached to, as after a reload or from the other device. */
async function attached(record = conversation({ live_run_id: 'run-7' })) {
  const run = heldStream();
  serve([{ id: 'msg-1', role: 'user', content: 'first question' }], record, run.response);
  show();
  await screen.findByText('first question');
  await run.send(
    { type: 'RUN_STARTED', threadId: 'conv-1', runId: 'run-7' },
    { type: 'TEXT_MESSAGE_START', messageId: 'live' },
    { type: 'TEXT_MESSAGE_CONTENT', messageId: 'live', delta: 'Working on it' },
  );
  await screen.findByText('Working on it');
  return run;
}

afterEach(() => {
  vi.unstubAllGlobals();
});

describe('a message that joins the running answer', () => {
  it('keeps its bubble when the run goes on writing', async () => {
    const run = await attached();
    sendPrompt('and the basil');
    await screen.findByText('and the basil');
    await run.send({ type: 'TEXT_MESSAGE_CONTENT', messageId: 'live', delta: ' still.' });
    await screen.findByText('Working on it still.');
    expect(screen.getByText('and the basil')).toBeInTheDocument();
    expect(screen.getAllByText(/Working on it/)).toHaveLength(1);
  });

  it('says so to a screen reader only, into a region that was there before the words', async () => {
    await attached();
    const regions = screen.getAllByRole('status');
    sendPrompt('and the basil');
    const said = await screen.findByText('Message sent — the turn was redirected.');
    const region = said.closest('[role="status"]');
    expect(region).toHaveClass('sr-only');
    expect(regions).toContain(region);
  });

  it('stops saying so when the answer ends', async () => {
    const record = conversation({ live_run_id: 'run-7' });
    const run = await attached(record);
    sendPrompt('and the basil');
    await screen.findByText('Message sent — the turn was redirected.');
    delete record.live_run_id;
    await run.send({ type: 'RUN_FINISHED', threadId: 'conv-1', runId: 'run-7' });
    await run.close();
    await waitFor(() => {
      expect(screen.queryByText('Message sent — the turn was redirected.')).toBeNull();
    });
  });

  it('writes no line about the run that goes on: Stop says it', async () => {
    await attached();
    expect(screen.queryByText(/A run is still in progress/)).toBeNull();
    expect(screen.getByRole('button', { name: /stop/i })).toBeInTheDocument();
  });
});

function messageOf(element: Element): HTMLElement {
  const message = element.closest<HTMLElement>('[data-message-id]');
  if (message === null) throw new Error('not inside a message');
  return message;
}

describe('a result Aura wrote by herself', () => {
  it('has Copy and no Regenerate, whatever its words', async () => {
    serve([
      { id: 'msg-1', role: 'user', content: 'ciao' },
      { id: 'msg-2', role: 'assistant', content: 'Eccomi.' },
      { id: 'msg-3', role: 'assistant', content: 'Water the basil.', record: true },
    ]);
    show();
    const result = messageOf(await screen.findByText('Water the basil.'));
    expect(within(result).getByRole('button', { name: 'Copy' })).toBeInTheDocument();
    expect(within(result).queryByRole('button', { name: 'Regenerate' })).toBeNull();
    const answer = messageOf(screen.getByText('Eccomi.'));
    expect(within(answer).getByRole('button', { name: 'Regenerate' })).toBeInTheDocument();
  });

  it('leaves the call that waits on its card waiting', async () => {
    const call = (id: string, more: Record<string, unknown> = {}) => ({
      id,
      function: { name: 'web_search', arguments: '{}' },
      ...more,
    });
    serve([
      { id: 'msg-1', role: 'user', content: 'ciao' },
      {
        id: 'msg-2',
        role: 'assistant',
        content: '',
        toolCalls: [call('a'), call('b', { awaitingInput: true, parked: true })],
      },
      { id: 'msg-3', role: 'tool', toolCallId: 'a', content: 'done' },
      { id: 'msg-4', role: 'assistant', content: 'Water the basil.', record: true },
    ]);
    show();
    await screen.findByText('Water the basil.');
    const line = screen.getByTestId('work-line');
    await waitFor(() => {
      expect(line).toHaveTextContent('waiting for you');
    });
    expect(line).not.toHaveTextContent('no result');
  });
});

describe('the first message of a chat', () => {
  it('has its time above it', async () => {
    serve([
      { id: 'msg-1', role: 'user', content: 'ciao', createdAt: '2026-12-20T15:58:00' },
      { id: 'msg-2', role: 'assistant', content: 'Eccomi.', createdAt: '2026-12-20T15:58:10' },
    ]);
    show();
    await screen.findByText('Eccomi.');
    expect(document.querySelectorAll('time')).toHaveLength(1);
    expect(document.querySelector('time')).toHaveTextContent(/Dec 20/);
  });
});

describe('a stopped answer', () => {
  it('speaks with one voice when part of the work is done', () => {
    render(<InterruptedRoundNotice reason="stopped" worked />);
    expect(screen.getByRole('status').textContent).toBe(
      'I stopped before answering. Part of the work is already done: check it before you send the question again.',
    );
  });

  it('says so in plain words', async () => {
    serve([
      { id: 'msg-1', role: 'user', content: 'ciao' },
      { id: 'msg-2', role: 'assistant', content: 'x', interrupted: 'stopped' },
    ]);
    show();
    expect(
      await screen.findByText('I stopped before answering. Send the question again when you like.'),
    ).toBeInTheDocument();
  });
});

describe('a message that is still being written', () => {
  it('says so until it ends, so that no room is kept under it meanwhile', async () => {
    const record = conversation({ live_run_id: 'run-7' });
    const run = await attached(record);
    expect(messageOf(screen.getByText('Working on it'))).toHaveAttribute('data-running');
    expect(messageOf(screen.getByText('first question'))).not.toHaveAttribute('data-running');
    delete record.live_run_id;
    await run.send({ type: 'RUN_FINISHED', threadId: 'conv-1', runId: 'run-7' });
    await run.close();
    await waitFor(() => {
      expect(messageOf(screen.getByText('Working on it'))).not.toHaveAttribute('data-running');
    });
  });
});
