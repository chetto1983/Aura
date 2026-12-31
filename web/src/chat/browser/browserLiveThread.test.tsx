import { fireEvent, screen, waitFor, within } from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import '../../i18n/i18n';
import { SidePanelContext, type SidePanelSlot } from '../../shell/sidePanelContext';
import { idleHands } from '../../test/idleHands';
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

/** The chat also follows its workers' stream, which is not the live view. */
const browserStreams = () =>
  FakeEventSource.opened.filter((source) => !source.url.includes('/swarm/'));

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
        url === '/threads/conv-1/messages?from=1'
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
    openArtifact: vi.fn(),
    sendToChat: vi.fn(() => true),
    ...idleHands(),
  } satisfies SidePanelSlot;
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
    const card = screen.getByRole('region', { name: 'Browser' });
    expect(within(card).getByText('Page open on youtube.com')).toBeTruthy();
    expect(screen.getAllByRole('region', { name: 'Browser' })).toEqual([card]);
    expect(browserStreams()).toEqual([]);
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

  it('has no button while the panel shows the session', async () => {
    stubThread(YOUTUBE_TURN);
    renderChat(
      <SidePanelContext.Provider value={slotSpies('default')}>
        <ExternalStoreChat threadId="conv-1" />
      </SidePanelContext.Provider>,
    );
    await screen.findByText('Open. Sign in when you are ready.');
    const card = screen.getByRole('region', { name: 'Browser' });
    expect(within(card).queryByRole('button')).toBeNull();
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

  it('does not auto-open a browser already present when the conversation loads', async () => {
    stubThread(YOUTUBE_TURN);
    const slot = slotSpies();
    renderChat(
      <SidePanelContext.Provider value={slot}>
        <ExternalStoreChat threadId="conv-1" />
      </SidePanelContext.Provider>,
    );
    await screen.findByText('Open. Sign in when you are ready.');
    expect(slot.autoOpenBrowser).not.toHaveBeenCalled();
    fireEvent.click(screen.getByRole('button', { name: 'Open' }));
    expect(slot.openBrowser).toHaveBeenCalledExactlyOnceWith('default');
  });

  it('says the running step in plain words, not by its tool', async () => {
    stubThread([
      { id: 'u-1', role: 'user', content: 'search aura' },
      openCall('c1', { url: 'https://www.youtube.com/' }),
      { id: 't-1', role: 'tool', toolCallId: 'c1', content: 'YouTube' },
      {
        id: 'a-2',
        role: 'assistant',
        content: '',
        toolCalls: [
          {
            id: 'c2',
            type: 'function',
            function: {
              name: 'browser__agent_browser_fill',
              arguments: '{"selector":"#q","text":"aura"}',
            },
          },
        ],
      },
    ]);
    renderChat(<ExternalStoreChat threadId="conv-1" />);
    const card = await screen.findByRole('region', { name: 'Browser' });
    expect(within(card).getByText('Page open on youtube.com')).toBeTruthy();
    expect(card.textContent).not.toMatch(/fill|#q/);
    expect(within(card).getByRole('link', { name: 'Open' })).toBeTruthy();
  });

  it('shows the ended look, with no button, once the agent closed the browser', async () => {
    stubThread([
      ...YOUTUBE_TURN.slice(0, 3),
      {
        id: 'a-2',
        role: 'assistant',
        content: '',
        toolCalls: [
          {
            id: 'c2',
            type: 'function',
            function: { name: 'browser__agent_browser_close', arguments: '{}' },
          },
        ],
      },
      { id: 't-2', role: 'tool', toolCallId: 'c2', content: 'closed' },
      { id: 'a-end', role: 'assistant', content: 'Done, closed.' },
    ]);
    const slot = slotSpies();
    renderChat(
      <SidePanelContext.Provider value={slot}>
        <ExternalStoreChat threadId="conv-1" />
      </SidePanelContext.Provider>,
    );
    const card = await screen.findByRole('region', { name: 'Browser' });
    await waitFor(() => {
      expect(within(card).getByText('Closed')).toBeTruthy();
    });
    expect(within(card).queryByRole('button')).toBeNull();
    expect(within(card).queryByRole('link')).toBeNull();
  });

  it('shows the card on the latest assistant message only', async () => {
    stubThread([
      { id: 'u-1', role: 'user', content: 'open the bank' },
      openCall('c1', { url: 'https://bank.example', session: 'bank' }),
      { id: 't-1', role: 'tool', toolCallId: 'c1', content: 'Bank' },
      { id: 'a-1', role: 'assistant', content: 'Sign in here.' },
      { id: 'u-2', role: 'user', content: 'now youtube' },
      openCall('c2', { url: 'https://www.youtube.com/' }),
      { id: 't-2', role: 'tool', toolCallId: 'c2', content: 'YouTube' },
      { id: 'a-2', role: 'assistant', content: 'YouTube is open.' },
    ]);
    renderChat(<ExternalStoreChat threadId="conv-1" />);
    await screen.findByText('YouTube is open.');
    const card = screen.getByRole('region', { name: 'Browser' });
    expect(within(card).getByText('Page open on youtube.com')).toBeTruthy();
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
    expect(screen.queryByRole('region', { name: 'Browser' })).toBeNull();
    expect(browserStreams()).toEqual([]);
  });
});
