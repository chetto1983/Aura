import { StrictMode } from 'react';
import { render } from '@testing-library/react';
import type { ThreadMessageLike } from '@assistant-ui/react';
import { afterAll, afterEach, beforeAll, beforeEach, describe, expect, it, vi } from 'vitest';
import i18n from '../../i18n/i18n';
import { SidePanelContext, type SidePanelSlot } from '../../shell/sidePanelContext';
import { idleHands } from '../../test/idleHands';
import { registerChatSender } from '../composer/chatSender';
import { readUnsent } from '../unsentText';
import { HandBack } from './HandBack';

// When the chat says for the person that they are done with the page. The whole way, with the real
// runtime, is in handBackThread.test.tsx.

const thread = vi.hoisted(() => ({ isRunning: false }));
vi.mock('@assistant-ui/react', () => ({
  useAuiState: (select: (state: { thread: typeof thread }) => unknown) => select({ thread }),
}));

const SAID = 'Ho finito nel navigatore, continua.';
const send = vi.fn<(text: string) => boolean>(() => true);
let unregister: () => void;

type Hands = Pick<SidePanelSlot, 'handedBack' | 'drivenSession'>;
const given = (seq: number): Hands => ({
  handedBack: { session: 'lavoro', seq },
  drivenSession: null,
});
const NONE: Hands = { handedBack: null, drivenSession: null };

function turn(step: { isError?: boolean; result?: string }, status?: ThreadMessageLike['status']) {
  return [
    { role: 'user', content: 'apri il portale' },
    {
      role: 'assistant',
      content: [
        {
          type: 'tool-call',
          toolCallId: 'c1',
          toolName: 'browser__agent_browser_click',
          argsText: '{"session":"lavoro"}',
          result: 'ok',
          ...step,
        },
        { type: 'text', text: 'Fatto.' },
      ],
      ...(status ? { status } : {}),
    },
  ] as ThreadMessageLike[];
}
const WELL = turn({});
const REFUSED = turn({ isError: true });

function chat(hands: Hands, messages: ThreadMessageLike[]) {
  const slot: SidePanelSlot = {
    shownSession: null,
    openBrowser: vi.fn(),
    autoOpenBrowser: vi.fn(),
    openArtifact: vi.fn(),
    sendToChat: vi.fn(() => true),
    ...idleHands(),
    ...hands,
  };
  return (
    <SidePanelContext.Provider value={slot}>
      <HandBack threadId="conv-1" running={thread.isRunning} messages={messages} />
    </SidePanelContext.Provider>
  );
}

beforeAll(async () => {
  await i18n.changeLanguage('it');
});
afterAll(async () => {
  await i18n.changeLanguage('en');
});
beforeEach(() => {
  thread.isRunning = false;
  localStorage.clear();
  send.mockClear();
  unregister = registerChatSender(send);
});
afterEach(() => {
  unregister();
});

describe('HandBack', () => {
  it('says it once, at once, when no turn runs, however the last one ended', () => {
    const view = render(chat(NONE, WELL));
    expect(send).not.toHaveBeenCalled();
    view.rerender(chat(given(1), WELL));
    view.rerender(chat(given(1), REFUSED));
    expect(send).toHaveBeenCalledExactlyOnceWith(SAID);
    view.rerender(chat(given(2), WELL));
    expect(send).toHaveBeenCalledTimes(2);
  });

  it('says it once under StrictMode', () => {
    const view = render(<StrictMode>{chat(NONE, WELL)}</StrictMode>);
    view.rerender(<StrictMode>{chat(given(1), WELL)}</StrictMode>);
    expect(send).toHaveBeenCalledOnce();
  });

  it('waits for a running turn, and says it when the turn stopped at the page', () => {
    thread.isRunning = true;
    const view = render(chat(NONE, REFUSED));
    view.rerender(chat(given(1), REFUSED));
    view.rerender(chat(given(1), [...REFUSED]));
    expect(send).not.toHaveBeenCalled();
    thread.isRunning = false;
    view.rerender(chat(given(1), REFUSED));
    view.rerender(chat(given(1), [...REFUSED]));
    expect(send).toHaveBeenCalledExactlyOnceWith(SAID);
  });

  it('says nothing after a running turn that went on by itself, then or later', () => {
    thread.isRunning = true;
    const view = render(chat(NONE, REFUSED));
    view.rerender(chat(given(1), REFUSED));
    thread.isRunning = false;
    view.rerender(chat(given(1), WELL));
    thread.isRunning = true;
    view.rerender(chat(given(1), REFUSED));
    thread.isRunning = false;
    view.rerender(chat(given(1), REFUSED));
    expect(send).not.toHaveBeenCalled();
  });

  it('says nothing over a turn that ends with the page still in the person’s hands', () => {
    thread.isRunning = true;
    const view = render(chat(NONE, REFUSED));
    view.rerender(chat(given(1), REFUSED));
    view.rerender(chat({ ...given(1), drivenSession: 'lavoro' }, REFUSED));
    thread.isRunning = false;
    view.rerender(chat({ ...given(1), drivenSession: 'lavoro' }, REFUSED));
    expect(send).not.toHaveBeenCalled();
    // Closed with X, much later.
    view.rerender(chat(given(1), REFUSED));
    expect(send).not.toHaveBeenCalled();
  });

  it('says nothing after X, whatever was handed back before the page was taken again', () => {
    thread.isRunning = true;
    const view = render(chat(NONE, REFUSED));
    view.rerender(chat(given(1), REFUSED));
    view.rerender(chat({ ...given(1), drivenSession: 'lavoro' }, REFUSED));
    view.rerender(chat(given(1), REFUSED));
    thread.isRunning = false;
    view.rerender(chat(given(1), REFUSED));
    expect(send).not.toHaveBeenCalled();
  });

  it('leaves the words in the box when the chat takes no message now', () => {
    send.mockReturnValueOnce(false);
    const view = render(chat(NONE, WELL));
    view.rerender(chat(given(1), WELL));
    view.rerender(chat(given(1), [...WELL]));
    expect(send).toHaveBeenCalledOnce();
    expect(readUnsent('conv-1')).toBe(SAID);
  });

  it('says nothing for a view that only closed', () => {
    const view = render(chat({ handedBack: null, drivenSession: 'lavoro' }, REFUSED));
    view.rerender(chat(NONE, REFUSED));
    expect(send).not.toHaveBeenCalled();
  });

  it('says nothing in another conversation, or in this one opened again', () => {
    thread.isRunning = true;
    const view = render(chat(NONE, REFUSED));
    view.rerender(chat(given(1), REFUSED));
    view.rerender(chat(NONE, REFUSED));
    thread.isRunning = false;
    view.rerender(chat(NONE, REFUSED));
    view.rerender(chat(given(1), REFUSED));
    expect(send).not.toHaveBeenCalled();
    view.unmount();
    render(chat(given(1), REFUSED));
    expect(send).not.toHaveBeenCalled();
  });

  it('does not go against a Stop', () => {
    thread.isRunning = true;
    const stopped = turn({ isError: true }, { type: 'incomplete', reason: 'cancelled' });
    const view = render(chat(NONE, REFUSED));
    view.rerender(chat(given(1), REFUSED));
    thread.isRunning = false;
    view.rerender(chat(given(1), stopped));
    expect(send).not.toHaveBeenCalled();
  });

  it('waits for a turn that is only parked on a question', () => {
    const parked = turn({ isError: true }, { type: 'requires-action', reason: 'interrupt' });
    const view = render(chat(NONE, parked));
    view.rerender(chat(given(1), parked));
    expect(send).not.toHaveBeenCalled();
    view.rerender(chat(given(1), REFUSED));
    expect(send).toHaveBeenCalledOnce();
  });
});
