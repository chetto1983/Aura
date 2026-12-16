import { fireEvent, screen, within } from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import '../../i18n/i18n';
import { SidePanelContext, type SidePanelBrowser } from '../../shell/sidePanelContext';
import { ExternalStoreChat } from '../ExternalStoreChat';
import { messagesSnapshotResponse, renderChat } from '../__tests__/chatTestHarness';

// The card under the agent's turn, through the REAL runtime and snapshot rehydration: the chat
// offers the browser the turn left open, and opens it in the panel beside the chat, so the user
// can sign in without the model having to write a link (the VM turn of 2026-09-27 wrote none).
// The live view itself belongs to the panel (ChatSidePanel), never to the message.

class FakeEventSource {
  static opened: FakeEventSource[] = [];
  readonly events = new Set<string>();
  closed = false;
  constructor(readonly url: string) {
    FakeEventSource.opened.push(this);
  }
  addEventListener(name: string) {
    this.events.add(name);
  }
  removeEventListener(name: string) {
    this.events.delete(name);
  }
  close() {
    this.closed = true;
  }
}

function openCall(id: string, args: object) {
  return {
    id: `a-${id}`,
    role: 'assistant',
    content: '',
    toolCalls: [
      {
        id,
        type: 'function',
        function: { name: 'browser__agent_browser_open', arguments: JSON.stringify(args) },
      },
    ],
  };
}

function stubThread(messages: readonly Record<string, unknown>[]): void {
  vi.stubGlobal(
    'fetch',
    vi.fn((url: unknown) =>
      Promise.resolve(
        url === '/threads/conv-1/messages'
          ? messagesSnapshotResponse(messages)
          : new Response('[]', { status: 200 }),
      ),
    ),
  );
}

const YOUTUBE_TURN = [
  { id: 'u-1', role: 'user', content: 'open youtube, I will log in' },
  openCall('c1', { url: 'https://www.youtube.com/' }),
  { id: 't-1', role: 'tool', toolCallId: 'c1', content: 'YouTube' },
  { id: 'a-end', role: 'assistant', content: 'Open. Sign in when you are ready.' },
];

function slotSpies(shownSession: string | null = null) {
  return {
    shownSession,
    openBrowser: vi.fn(),
    autoOpenBrowser: vi.fn(),
  } satisfies SidePanelBrowser;
}

describe('browser card in the thread', () => {
  beforeEach(() => {
    FakeEventSource.opened = [];
    vi.stubGlobal('EventSource', FakeEventSource);
  });
  afterEach(() => {
    vi.unstubAllGlobals();
  });

  it('shows the card under the latest turn, not the live view', async () => {
    stubThread(YOUTUBE_TURN);
    renderChat(<ExternalStoreChat threadId="conv-1" />);
    await screen.findByText('Open. Sign in when you are ready.');
    const card = screen.getByRole('region', { name: 'Browser session' });
    expect(within(card).getByText('www.youtube.com')).toBeTruthy();
    expect(screen.queryByRole('region', { name: 'Live browser' })).toBeNull();
    expect(FakeEventSource.opened).toEqual([]);
  });

  it('opens the panel from the card', async () => {
    stubThread(YOUTUBE_TURN);
    const slot = slotSpies();
    renderChat(
      <SidePanelContext.Provider value={slot}>
        <ExternalStoreChat threadId="conv-1" />
      </SidePanelContext.Provider>,
    );
    await screen.findByText('Open. Sign in when you are ready.');
    fireEvent.click(screen.getByRole('button', { name: 'Open' }));
    expect(slot.openBrowser).toHaveBeenCalledExactlyOnceWith('default');
  });

  it('says the panel shows the session once it does', async () => {
    stubThread(YOUTUBE_TURN);
    renderChat(
      <SidePanelContext.Provider value={slotSpies('default')}>
        <ExternalStoreChat threadId="conv-1" />
      </SidePanelContext.Provider>,
    );
    await screen.findByText('Open. Sign in when you are ready.');
    expect(screen.getByRole('button', { name: 'Open on the right' })).toBeTruthy();
    expect(screen.queryByRole('button', { name: 'Open' })).toBeNull();
  });

  it('links to the full page when no panel hosts the card', async () => {
    stubThread(YOUTUBE_TURN);
    renderChat(<ExternalStoreChat threadId="conv-1" />);
    await screen.findByText('Open. Sign in when you are ready.');
    const link = screen.getByRole('link', { name: 'Open' });
    expect(link.getAttribute('href')).toBe('/browser/default');
    expect(link.getAttribute('target')).toBe('_blank');
    expect(link.getAttribute('rel')).toBe('noopener');
  });

  it('auto-opens the latest turn once', async () => {
    stubThread(YOUTUBE_TURN);
    const slot = slotSpies();
    renderChat(
      <SidePanelContext.Provider value={slot}>
        <ExternalStoreChat threadId="conv-1" />
      </SidePanelContext.Provider>,
    );
    await screen.findByText('Open. Sign in when you are ready.');
    expect(slot.autoOpenBrowser).toHaveBeenCalledExactlyOnceWith('default', 'conv-1:1:default');
  });

  it('leaves an earlier turn closed once the user has answered it', async () => {
    stubThread([
      { id: 'u-1', role: 'user', content: 'open the bank' },
      openCall('c1', { url: 'https://bank.example', session: 'bank' }),
      { id: 't-1', role: 'tool', toolCallId: 'c1', content: 'Bank' },
      { id: 'a-end', role: 'assistant', content: 'Sign in here.' },
      { id: 'u-2', role: 'user', content: 'thanks, that is all' },
      { id: 'a-2', role: 'assistant', content: 'You are welcome.' },
    ]);
    renderChat(<ExternalStoreChat threadId="conv-1" />);
    await screen.findByText('You are welcome.');
    expect(screen.queryByRole('region', { name: 'Live browser' })).toBeNull();
    expect(FakeEventSource.opened).toEqual([]);
  });
});
