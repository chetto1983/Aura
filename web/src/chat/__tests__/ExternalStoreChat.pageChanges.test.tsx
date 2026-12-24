import { act, screen, waitFor } from '@testing-library/react';
import { afterEach, describe, expect, it, vi } from 'vitest';
import '../../i18n/i18n';
import { ExternalStoreChat } from '../ExternalStoreChat';
import { packPins } from '../artifacts/pins/packPins';
import { sendToChat } from '../composer/chatSender';
import {
  isHistoryURL,
  jsonResponse,
  messagesSnapshotResponse,
  renderChat,
} from './chatTestHarness';

// The changes asked in a page Aura made: a message of the chat like any other for the agent, and in
// a person's words for who reads it.
const packed = packPins({
  fileName: 'kpi.html',
  version: null,
  boxPath: '/workspace/artifacts/kpi.html',
  page: '',
  pins: [
    {
      n: 1,
      kind: 'element',
      tag: 'h1',
      text: 'Ordini',
      selector: 'body>h1',
      rect: { x: 0, y: 0, width: 1, height: 1 },
      note: 'rendilo *blu*',
    },
  ],
});

function serve(messages: readonly Record<string, unknown>[], answer: 'hold' | 'refuse' = 'hold') {
  const runs: string[] = [];
  vi.stubGlobal(
    'fetch',
    vi.fn((url: unknown, init?: RequestInit) => {
      if (isHistoryURL(url)) return Promise.resolve(messagesSnapshotResponse(messages));
      if (url === '/agent/run') {
        const body = JSON.parse(init?.body as string) as { messages: { content: string }[] };
        runs.push(body.messages[0]?.content ?? '');
        if (answer === 'refuse') return Promise.resolve(new Response('', { status: 400 }));
        return new Promise<Response>(() => undefined);
      }
      return Promise.resolve(jsonResponse([]));
    }),
  );
  return runs;
}

describe('the changes asked in a page', () => {
  afterEach(() => {
    vi.unstubAllGlobals();
  });

  it('go as a message of their own and read as what was asked', async () => {
    const runs = serve([{ id: 'msg-0', role: 'user', content: 'fammi una pagina' }]);
    renderChat(<ExternalStoreChat threadId="conv-1" />);
    await screen.findByText('fammi una pagina');
    let sent = false;
    act(() => {
      sent = sendToChat(packed, () => undefined);
    });
    expect(sent).toBe(true);
    await waitFor(() => {
      expect(runs).toEqual([packed]);
    });
    expect(await screen.findByText('Changes to kpi.html')).toBeTruthy();
    expect(screen.getByText('Title “Ordini”')).toBeTruthy();
    expect(screen.getByText('rendilo *blu*')).toBeTruthy();
    expect(screen.queryByText(/Selector/)).toBeNull();
  });

  it('go back where they were written, not in the composer, when Aura cannot take them yet', async () => {
    const runs = serve([{ id: 'msg-0', role: 'user', content: 'fammi una pagina' }]);
    renderChat(<ExternalStoreChat threadId="conv-1" />);
    await screen.findByText('fammi una pagina');
    act(() => {
      sendToChat('prima', () => undefined);
    });
    await waitFor(() => {
      expect(runs).toEqual(['prima']);
    });
    // That run is live and has said no id yet: there is nothing to steer.
    const undelivered = vi.fn();
    act(() => {
      expect(sendToChat(packed, undelivered)).toBe(true);
    });
    await waitFor(() => {
      expect(undelivered).toHaveBeenCalledOnce();
    });
    expect(screen.getByRole<HTMLTextAreaElement>('textbox').value).toBe('');
  });

  it('go back where they were written when the request does not reach Aura', async () => {
    serve([{ id: 'msg-1', role: 'user', content: 'fammi una pagina' }], 'refuse');
    renderChat(<ExternalStoreChat threadId="conv-1" />);
    await screen.findByText('fammi una pagina');
    const undelivered = vi.fn();
    act(() => {
      sendToChat(packed, undelivered);
    });
    await waitFor(() => {
      expect(undelivered).toHaveBeenCalledOnce();
    });
    expect(screen.getByRole<HTMLTextAreaElement>('textbox').value).toBe('');
  });

  it('read the same from the history, with nothing to edit', async () => {
    serve([
      { id: 'msg-1', role: 'user', content: 'fammi una pagina' },
      { id: 'msg-2', role: 'user', content: packed },
    ]);
    renderChat(<ExternalStoreChat threadId="conv-1" />);
    expect(await screen.findByText('Changes to kpi.html')).toBeTruthy();
    expect(screen.getAllByRole('button', { name: 'Copy' })).toHaveLength(2);
    expect(screen.getAllByRole('button', { name: 'Edit' })).toHaveLength(1);
  });
});
