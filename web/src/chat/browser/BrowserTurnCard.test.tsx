import { fireEvent, render, screen, within } from '@testing-library/react';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import '../../i18n/i18n';
import { SidePanelContext, type SidePanelSlot } from '../../shell/sidePanelContext';
import { BrowserTurnCard } from './BrowserTurnCard';
import type { TurnBrowser } from './liveBrowserSession';

// The thread's running state is the one thing the card reads from the runtime, so the test
// owns it; the history-load case through the real runtime is in browserLiveThread.test.tsx.
const thread = vi.hoisted(() => ({ isRunning: false }));
vi.mock('@assistant-ui/react', () => ({
  useAuiState: (select: (state: { thread: typeof thread }) => unknown) => select({ thread }),
}));

const BASE = { turnStart: 1, site: 'www.youtube.com' };
const OPEN_STEP = { verb: 'open', summary: '', running: false, failed: false };

function slotSpies(): SidePanelSlot {
  return {
    shownSession: null,
    openBrowser: vi.fn(),
    autoOpenBrowser: vi.fn(),
    openArtifact: vi.fn(),
    sendToChat: vi.fn(() => true),
  };
}

function card(slot: SidePanelSlot, browser: TurnBrowser) {
  return (
    <SidePanelContext.Provider value={slot}>
      <BrowserTurnCard browser={browser} conversationId="conv-1" />
    </SidePanelContext.Provider>
  );
}

describe('BrowserTurnCard auto-open', () => {
  beforeEach(() => {
    thread.isRunning = false;
  });

  it('opens a session settled during a running turn, once', () => {
    thread.isRunning = true;
    const slot = slotSpies();
    const settled = { ...BASE, session: 'default', step: OPEN_STEP };
    const { rerender } = render(
      card(slot, { ...BASE, session: null, step: { ...OPEN_STEP, running: true } }),
    );
    expect(slot.autoOpenBrowser).not.toHaveBeenCalled();
    rerender(card(slot, settled));
    rerender(card(slot, { ...settled }));
    expect(slot.autoOpenBrowser).toHaveBeenCalledWith('default', 'conv-1:1:default');
    expect(new Set(vi.mocked(slot.autoOpenBrowser).mock.calls.map(([, key]) => key)).size).toBe(1);
  });

  it('leaves a session to the button when the thread is not running', () => {
    const slot = slotSpies();
    render(card(slot, { ...BASE, session: 'default', step: OPEN_STEP }));
    expect(slot.autoOpenBrowser).not.toHaveBeenCalled();
    expect(screen.getByRole('button', { name: 'Open' })).toBeTruthy();
  });
});

describe('BrowserTurnCard button', () => {
  it('stays enabled while the panel shows the session, and a click opens it again', () => {
    const slot = { ...slotSpies(), shownSession: 'default' };
    render(card(slot, { ...BASE, session: 'default', step: OPEN_STEP }));
    const button = screen.getByRole('button', { name: 'Shown on the right' });
    expect(button.hasAttribute('disabled')).toBe(false);
    fireEvent.click(button);
    expect(slot.openBrowser).toHaveBeenCalledExactlyOnceWith('default');
  });

  it('titles the card with the session when no site is known', () => {
    render(card(slotSpies(), { turnStart: 1, site: '', session: 'bank', step: OPEN_STEP }));
    expect(screen.getByText('bank')).toBeTruthy();
  });
});

describe('BrowserTurnCard stopped look', () => {
  it('says the browser closed after a close', () => {
    render(
      card(slotSpies(), {
        ...BASE,
        session: null,
        step: { ...OPEN_STEP, verb: 'close', summary: 'gmail' },
      }),
    );
    const region = screen.getByRole('region', { name: 'Browser session' });
    expect(within(region).getByText('Browser closed')).toBeTruthy();
    expect(within(region).queryByText(/close ·|^close$/)).toBeNull();
    expect(within(region).queryByRole('button')).toBeNull();
  });

  it('says the step failed, not that the browser closed, and names the card when no site is known', () => {
    render(
      card(slotSpies(), {
        turnStart: 1,
        site: '',
        session: null,
        step: { ...OPEN_STEP, failed: true },
      }),
    );
    const region = screen.getByRole('region', { name: 'Browser session' });
    expect(within(region).getByText('Browser step failed')).toBeTruthy();
    expect(within(region).queryByText('Browser closed')).toBeNull();
    expect(within(region).getAllByText('Browser session')).toHaveLength(1);
  });

  it('says nothing while the first call still runs', () => {
    render(card(slotSpies(), { ...BASE, session: null, step: { ...OPEN_STEP, running: true } }));
    expect(screen.queryByText('Browser closed')).toBeNull();
    expect(screen.queryByText('Browser step failed')).toBeNull();
  });
});
