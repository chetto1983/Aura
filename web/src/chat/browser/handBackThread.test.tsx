import { act, fireEvent, screen, waitFor } from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import '../../i18n/i18n';
import { SidePanelContext, type SidePanelSlot } from '../../shell/sidePanelContext';
import { useBrowserHands } from '../../shell/useBrowserHands';
import { FakeEventSource } from '../../test/fakeEventSource';
import {
  jsonResponse,
  messagesSnapshotResponse,
  renderChat,
  sendPrompt,
  sseBody,
} from '../__tests__/chatTestHarness';
import { ExternalStoreChat } from '../ExternalStoreChat';

// "Riconsegna" through the real chat: Aura's turn starts from the hand-back, with the message in the
// person's own words, and never while she is still at work.

const SAID = "I'm done in the browser, go on.";

type Frame = Record<string, unknown>;

/** One turn of Aura, open until the test ends it. */
interface Turn {
  readonly said: string;
  readonly say: (...frames: readonly Frame[]) => void;
  readonly end: () => Promise<void>;
}

let turns: Turn[];
let urls: string[];

function startTurn(init: RequestInit | undefined): Response {
  const run = `r${String(turns.length + 1)}`;
  let controller: ReadableStreamDefaultController<Uint8Array>;
  const body = new ReadableStream<Uint8Array>({
    start(opened) {
      controller = opened;
    },
  });
  const say = (...frames: readonly Frame[]) => {
    controller.enqueue(new TextEncoder().encode(sseBody(frames)));
  };
  say({ type: 'RUN_STARTED', threadId: 'conv-1', runId: run });
  turns.push({
    said: init?.body as string,
    say,
    end: () =>
      act(async () => {
        say({ type: 'RUN_FINISHED', threadId: 'conv-1', runId: run });
        controller.close();
        await new Promise((resolve) => setTimeout(resolve, 0));
      }),
  });
  return new Response(body, { status: 200, headers: { 'Content-Type': 'text/event-stream' } });
}

function Shell() {
  const hands = useBrowserHands('conv-1');
  const slot: SidePanelSlot = {
    shownSession: 'default',
    openBrowser: vi.fn(),
    autoOpenBrowser: vi.fn(),
    openArtifact: vi.fn(),
    sendToChat: vi.fn(() => true),
    ...hands,
  };
  return (
    <SidePanelContext.Provider value={slot}>
      <ExternalStoreChat threadId="conv-1" />
      <button
        type="button"
        onClick={() => {
          hands.handBack('default');
        }}
      >
        the view hands back
      </button>
    </SidePanelContext.Provider>
  );
}

/** A call on the page: refused, as it is while a person has it, or done. */
const click = (id: string, refused: boolean): Frame[] => [
  { type: 'TOOL_CALL_START', toolCallId: id, toolCallName: 'browser__agent_browser_click' },
  { type: 'TOOL_CALL_ARGS', toolCallId: id, delta: '{"selector":"@e1"}' },
  { type: 'TOOL_CALL_END', toolCallId: id },
  { type: 'TOOL_CALL_RESULT', messageId: `t-${id}`, toolCallId: id, content: 'x' },
  ...(refused
    ? [
        {
          type: 'CUSTOM',
          name: 'aura.tool_outcome',
          value: { tool_call_id: id, outcome: 'error' },
        },
      ]
    : []),
];

const handBack = () => {
  fireEvent.click(screen.getByRole('button', { name: 'the view hands back' }));
};
const settle = () =>
  act(async () => {
    await new Promise((resolve) => setTimeout(resolve, 20));
  });

async function openChat() {
  renderChat(<Shell />);
  await screen.findByText('Sign in when you are ready.');
}

beforeEach(() => {
  turns = [];
  urls = [];
  vi.stubGlobal('EventSource', FakeEventSource);
  vi.stubGlobal(
    'fetch',
    vi.fn((url: string, init?: RequestInit) => {
      urls.push(url);
      if (url.startsWith('/threads/'))
        return Promise.resolve(
          messagesSnapshotResponse([
            { id: 'u-1', role: 'user', content: 'open the portal' },
            { id: 'a-1', role: 'assistant', content: 'Sign in when you are ready.' },
          ]),
        );
      return Promise.resolve(url === '/agent/run' ? startTurn(init) : jsonResponse([]));
    }),
  );
});

afterEach(() => {
  vi.unstubAllGlobals();
});

describe('handing the page back to Aura', () => {
  it('starts her turn at once when she is waiting, with the person’s own words', async () => {
    await openChat();
    handBack();
    const said = await screen.findByText(SAID);
    expect(said.closest('[data-message-role="user"]')).not.toBeNull();
    await settle();
    expect(turns.map((turn) => turn.said.includes(SAID))).toEqual([true]);
    await turns[0]?.end();
    await settle();
    expect(turns).toHaveLength(1);
  });

  it('waits for the turn that is running, and goes on from one that stopped at the page', async () => {
    await openChat();
    sendPrompt('press the button');
    await waitFor(() => {
      expect(turns).toHaveLength(1);
    });
    await act(async () => {
      turns[0]?.say(...click('c1', true));
      await Promise.resolve();
    });
    await settle();
    handBack();
    await settle();
    expect(turns).toHaveLength(1);
    expect(screen.queryByText(SAID)).toBeNull();
    await turns[0]?.end();
    expect(await screen.findByText(SAID)).toBeTruthy();
    await settle();
    expect(turns.map((turn) => turn.said.includes(SAID))).toEqual([false, true]);
    // A message, and not a word added to a turn that is over.
    expect(urls.filter((url) => url.includes('steer'))).toEqual([]);
  });

  it('says nothing after a turn that went on by itself', async () => {
    await openChat();
    sendPrompt('press the button');
    await waitFor(() => {
      expect(turns).toHaveLength(1);
    });
    handBack();
    await act(async () => {
      turns[0]?.say(...click('c1', true), ...click('c2', false));
      await Promise.resolve();
    });
    await settle();
    await turns[0]?.end();
    await settle();
    expect(turns).toHaveLength(1);
    expect(screen.queryByText(SAID)).toBeNull();
  });

  it('does not go against Stop', async () => {
    await openChat();
    sendPrompt('press the button');
    await waitFor(() => {
      expect(turns).toHaveLength(1);
    });
    await act(async () => {
      turns[0]?.say(...click('c1', true));
      await Promise.resolve();
    });
    await settle();
    handBack();
    fireEvent.click(screen.getByRole('button', { name: 'Stop the current response' }));
    await settle();
    await settle();
    expect(turns).toHaveLength(1);
    expect(screen.queryByText(SAID)).toBeNull();
  });
});
