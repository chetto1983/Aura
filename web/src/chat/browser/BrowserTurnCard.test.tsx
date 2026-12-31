import { StrictMode } from 'react';
import { act, fireEvent, render, screen, within } from '@testing-library/react';
import { afterAll, afterEach, beforeAll, beforeEach, describe, expect, it, vi } from 'vitest';
import i18n from '../../i18n/i18n';
import { SidePanelContext, type SidePanelSlot } from '../../shell/sidePanelContext';
import { idleHands } from '../../test/idleHands';
import { BrowserTurnCard } from './BrowserTurnCard';
import type { TurnBrowser, TurnBrowserStep } from './liveBrowserSession';

// The thread's running state is the one thing the card reads from the runtime, so the test
// owns it; the history-load case through the real runtime is in browserLiveThread.test.tsx.
const thread = vi.hoisted(() => ({ isRunning: false }));
vi.mock('@assistant-ui/react', () => ({
  useAuiState: (select: (state: { thread: typeof thread }) => unknown) => select({ thread }),
}));

const OPEN_STEP: TurnBrowserStep = { verb: 'open', running: false, failed: false };
const READ_STEP: TurnBrowserStep = { ...OPEN_STEP, verb: 'snapshot' };

function turn(over: Partial<TurnBrowser> = {}): TurnBrowser {
  const session = over.session === undefined ? 'lavoro' : over.session;
  return {
    session,
    view: session,
    turnStart: 1,
    site: 'it.wikipedia.org',
    step: READ_STEP,
    callId: 'call-1',
    ...over,
  };
}

function slotSpies(shownSession: string | null = null): SidePanelSlot {
  return {
    shownSession,
    openBrowser: vi.fn(),
    autoOpenBrowser: vi.fn(),
    openArtifact: vi.fn(),
    sendToChat: vi.fn(() => true),
    ...idleHands(),
  };
}

function card(slot: SidePanelSlot, browser: TurnBrowser, conversationId = 'conv-1') {
  return (
    <SidePanelContext.Provider value={slot}>
      <BrowserTurnCard browser={browser} conversationId={conversationId} />
    </SidePanelContext.Provider>
  );
}

// The server's side of the picture: what it answers next, and what was asked.
let answer: () => Promise<Response>;
const asked: string[] = [];
const signals: AbortSignal[] = [];
const made: string[] = [];
const revoked: string[] = [];
let visibility: DocumentVisibilityState = 'visible';

const jpeg = () =>
  Promise.resolve(
    new Response(new Blob(['jpeg']), { status: 200, headers: { 'Content-Type': 'image/jpeg' } }),
  );
const refused = (status: number, error: string) => () =>
  Promise.resolve(new Response(JSON.stringify({ error }), { status }));
const noBrowser = refused(404, 'no_browser');
const inControl = refused(409, 'in_control');

const settle = () =>
  act(async () => {
    await new Promise((resolve) => setTimeout(resolve, 0));
  });
const picture = () => screen.queryByRole('img', { name: 'La pagina aperta nel navigatore' });
const region = () => screen.getByRole('region', { name: 'Navigatore' });
const line = (text: string) => within(region()).getByText(text);
const openButton = () => within(region()).queryByRole('button', { name: 'Apri' });
const noButton = () => within(region()).queryByRole('button') === null;

function show(state: DocumentVisibilityState) {
  visibility = state;
  act(() => {
    document.dispatchEvent(new Event('visibilitychange'));
  });
}

beforeAll(async () => {
  await i18n.changeLanguage('it');
});
afterAll(async () => {
  await i18n.changeLanguage('en');
});

beforeEach(() => {
  thread.isRunning = false;
  answer = jpeg;
  visibility = 'visible';
  asked.length = 0;
  signals.length = 0;
  made.length = 0;
  revoked.length = 0;
  vi.spyOn(document, 'visibilityState', 'get').mockImplementation(() => visibility);
  vi.stubGlobal(
    'fetch',
    vi.fn((url: string, init?: RequestInit) => {
      asked.push(url);
      if (init?.signal) signals.push(init.signal);
      return answer();
    }),
  );
  URL.createObjectURL = vi.fn(() => {
    const url = `blob:${String(made.length)}`;
    made.push(url);
    return url;
  });
  URL.revokeObjectURL = vi.fn((url: string) => {
    revoked.push(url);
  });
});
afterEach(() => {
  vi.restoreAllMocks();
  vi.unstubAllGlobals();
  vi.useRealTimers();
});

describe('BrowserTurnCard auto-open', () => {
  it('opens a session settled during a running turn, once', () => {
    thread.isRunning = true;
    const slot = slotSpies();
    const settled = turn({ session: 'default' });
    const { rerender } = render(
      card(slot, turn({ session: null, step: { ...OPEN_STEP, running: true } })),
    );
    expect(slot.autoOpenBrowser).not.toHaveBeenCalled();
    rerender(card(slot, settled));
    rerender(card(slot, { ...settled }));
    expect(slot.autoOpenBrowser).toHaveBeenCalledWith('default', 'conv-1:1:default');
    expect(new Set(vi.mocked(slot.autoOpenBrowser).mock.calls.map(([, key]) => key)).size).toBe(1);
  });

  it('leaves a session to the button when the thread is not running', () => {
    const slot = slotSpies();
    render(card(slot, turn()));
    expect(slot.autoOpenBrowser).not.toHaveBeenCalled();
    fireEvent.click(screen.getByRole('button', { name: 'Apri' }));
    expect(slot.openBrowser).toHaveBeenCalledExactlyOnceWith('lavoro');
  });
});

describe('BrowserTurnCard states', () => {
  it.each([
    ['open', 'Sta aprendo it.wikipedia.org'],
    ['snapshot', 'Sta leggendo it.wikipedia.org'],
    ['fill', 'Sta compilando un modulo su it.wikipedia.org'],
    ['click', 'Sta usando it.wikipedia.org'],
  ])('says in plain words what Aura is doing with %s', async (verb, words) => {
    thread.isRunning = true;
    render(card(slotSpies(), turn({ step: { ...READ_STEP, verb } })));
    await settle();
    expect(line('Navigatore')).toBeTruthy();
    expect(line(words)).toBeTruthy();
    expect(openButton()).not.toBeNull();
  });

  it('has a line with no button while the first call still runs, and asks for no picture', async () => {
    thread.isRunning = true;
    render(card(slotSpies(), turn({ session: null, step: { ...OPEN_STEP, running: true } })));
    await settle();
    expect(line('Sta aprendo it.wikipedia.org')).toBeTruthy();
    expect(noButton()).toBe(true);
    expect(asked).toEqual([]);
  });

  it('keeps the line and drops the button while the panel shows the session', async () => {
    thread.isRunning = true;
    render(card(slotSpies('lavoro'), turn()));
    await settle();
    expect(line('Sta leggendo it.wikipedia.org')).toBeTruthy();
    expect(noButton()).toBe(true);
  });

  it('says the person has the control, with no button while the view is open', async () => {
    thread.isRunning = true;
    answer = inControl;
    render(card(slotSpies('lavoro'), turn()));
    await settle();
    expect(line('In pausa: il controllo è tuo')).toBeTruthy();
    expect(noButton()).toBe(true);
    expect(picture()).toBeNull();
  });

  it('says so too when the control was taken on another device', async () => {
    thread.isRunning = true;
    answer = inControl;
    render(card(slotSpies(), turn()));
    await settle();
    expect(line('In pausa: il controllo è tuo')).toBeTruthy();
    expect(openButton()).not.toBeNull();
  });

  it('says so from the view in this window, and asks for no picture', async () => {
    thread.isRunning = true;
    const slot = { ...slotSpies('lavoro'), drivenSession: 'lavoro' };
    const view = render(card(slot, turn()));
    await settle();
    expect(line('In pausa: il controllo è tuo')).toBeTruthy();
    expect(noButton()).toBe(true);
    expect(asked).toEqual([]);

    // Handed back: the page is another, and the card looks at it once.
    view.rerender(card({ ...slot, drivenSession: null, browserFreed: 1 }, turn()));
    await settle();
    expect(line('Sta leggendo it.wikipedia.org')).toBeTruthy();
    expect(asked).toHaveLength(1);
  });

  it('is not paused by a page of another session', async () => {
    render(card({ ...slotSpies(), drivenSession: 'altro' }, turn()));
    await settle();
    expect(line('Aperto su it.wikipedia.org')).toBeTruthy();
  });

  it('looks again when a view that closed has given the page back, and not before', async () => {
    vi.useFakeTimers();
    const view = render(card(slotSpies('lavoro'), turn()));
    await act(() => vi.advanceTimersByTimeAsync(0));
    view.rerender(card(slotSpies(), turn()));
    await act(() => vi.advanceTimersByTimeAsync(5000));
    expect(asked).toHaveLength(1);
    view.rerender(card({ ...slotSpies(), browserFreed: 1 }, turn()));
    await act(() => vi.advanceTimersByTimeAsync(0));
    expect(asked).toHaveLength(2);
    await act(() => vi.advanceTimersByTimeAsync(60_000));
    expect(asked).toHaveLength(2);
  });

  it('does not ask again by itself where the control is on another device', async () => {
    vi.useFakeTimers();
    answer = inControl;
    render(card(slotSpies(), turn()));
    await act(() => vi.advanceTimersByTimeAsync(60_000));
    expect(line('In pausa: il controllo è tuo')).toBeTruthy();
    expect(asked).toHaveLength(1);
  });

  it('says the page is open once the turn is over', async () => {
    render(card(slotSpies(), turn()));
    await settle();
    expect(line('Aperto su it.wikipedia.org')).toBeTruthy();
    expect(openButton()).not.toBeNull();
  });

  it('reads closed when the turn is over and there is no browser', async () => {
    answer = noBrowser;
    render(card(slotSpies(), turn()));
    await settle();
    expect(line('Chiuso')).toBeTruthy();
    expect(noButton()).toBe(true);
    expect(picture()).toBeNull();
  });

  it('does not read closed while the turn runs', async () => {
    thread.isRunning = true;
    answer = noBrowser;
    render(card(slotSpies(), turn()));
    await settle();
    expect(line('Sta leggendo it.wikipedia.org')).toBeTruthy();
    expect(screen.queryByText('Chiuso')).toBeNull();
  });

  it('reads closed after Aura closed the browser, asking nothing', async () => {
    render(card(slotSpies(), turn({ session: null, step: { ...OPEN_STEP, verb: 'close' } })));
    await settle();
    expect(line('Chiuso')).toBeTruthy();
    expect(noButton()).toBe(true);
    expect(asked).toEqual([]);
  });

  it('reads closed for a call that never settled in a turn that is over', () => {
    render(card(slotSpies(), turn({ session: null, step: { ...OPEN_STEP, running: true } })));
    expect(line('Chiuso')).toBeTruthy();
    expect(screen.queryByText(/^Sta /)).toBeNull();
  });

  it('says a failed step left nothing open', () => {
    render(card(slotSpies(), turn({ session: null, step: { ...OPEN_STEP, failed: true } })));
    expect(line('Non è riuscita ad aprire la pagina')).toBeTruthy();
    expect(noButton()).toBe(true);
  });

  // The turn's only call is a click that failed: nothing says the page is open, and it may be.
  const FAILED_CLICK = turn({
    session: null,
    view: 'lavoro',
    step: { verb: 'click', running: false, failed: true },
  });

  it('asks the browser itself about the page a failed click was on', async () => {
    render(card(slotSpies(), FAILED_CLICK));
    await settle();
    expect(asked).toEqual(['/api/browser/sessions/lavoro/picture']);
    expect(line('Aperto su it.wikipedia.org')).toBeTruthy();
    expect(picture()).not.toBeNull();
    expect(openButton()).not.toBeNull();
    expect(screen.queryByText('Non è riuscita ad aprire la pagina')).toBeNull();
  });

  it('reads closed after a failed click when there is no browser', async () => {
    answer = noBrowser;
    render(card(slotSpies(), FAILED_CLICK));
    await settle();
    expect(line('Chiuso')).toBeTruthy();
    expect(noButton()).toBe(true);
  });

  it('says the person has the control after a click refused for it, with the way in', async () => {
    answer = inControl;
    const slot = slotSpies();
    render(card(slot, FAILED_CLICK));
    await settle();
    expect(line('In pausa: il controllo è tuo')).toBeTruthy();
    fireEvent.click(screen.getByRole('button', { name: 'Apri' }));
    expect(slot.openBrowser).toHaveBeenCalledExactlyOnceWith('lavoro');
  });

  it('never opens the view by itself for a page it only hopes is there', async () => {
    thread.isRunning = true;
    const slot = slotSpies();
    render(card(slot, FAILED_CLICK));
    await settle();
    expect(line('Sta usando it.wikipedia.org')).toBeTruthy();
    expect(openButton()).not.toBeNull();
    expect(slot.autoOpenBrowser).not.toHaveBeenCalled();
  });

  it('asks the browser about the page after a close that failed', async () => {
    const closeFailed = turn({
      session: null,
      view: 'lavoro',
      step: { verb: 'close', running: false, failed: true },
    });
    render(card(slotSpies(), closeFailed));
    await settle();
    expect(line('Aperto su it.wikipedia.org')).toBeTruthy();
    expect(openButton()).not.toBeNull();
  });

  it('words a page with no site without one', async () => {
    thread.isRunning = true;
    const view = render(card(slotSpies(), turn({ site: '' })));
    await settle();
    expect(line('Sta leggendo la pagina')).toBeTruthy();
    thread.isRunning = false;
    view.rerender(card(slotSpies(), turn({ site: '' })));
    await settle();
    expect(line('Aperto')).toBeTruthy();
  });

  it('never shows a tool or a session name', async () => {
    thread.isRunning = true;
    const { container } = render(
      card(slotSpies(), turn({ step: { ...READ_STEP, verb: 'get_text' } })),
    );
    await settle();
    expect(container.textContent).not.toMatch(/get_text|lavoro|agent_browser/);
  });

  it('links to the page of its own where no panel hosts the card', async () => {
    render(<BrowserTurnCard browser={turn()} conversationId="conv-1" />);
    await settle();
    expect(screen.getByRole('link', { name: 'Apri' }).getAttribute('href')).toBe('/browser/lavoro');
  });
});

describe('BrowserTurnCard picture', () => {
  it('asks for one picture and shows it, then again only when the step changes', async () => {
    thread.isRunning = true;
    const view = render(card(slotSpies(), turn()));
    await settle();
    expect(asked).toEqual(['/api/browser/sessions/lavoro/picture']);
    expect(picture()?.getAttribute('src')).toBe('blob:0');
    // A streamed delta rebuilds the same step.
    view.rerender(card(slotSpies(), turn({ step: { ...READ_STEP } })));
    await settle();
    expect(asked).toHaveLength(1);
    view.rerender(card(slotSpies(), turn({ callId: 'call-2' })));
    await settle();
    expect(asked).toHaveLength(2);
    const running = { ...READ_STEP, running: true };
    view.rerender(card(slotSpies(), turn({ callId: 'call-2', step: running })));
    await settle();
    expect(asked).toHaveLength(3);
    expect(picture()?.getAttribute('src')).toBe('blob:2');
    expect(revoked).toEqual(['blob:0', 'blob:1']);
    view.unmount();
    expect(revoked).toEqual(['blob:0', 'blob:1', 'blob:2']);
  });

  it('asks on no timer', async () => {
    vi.useFakeTimers();
    render(card(slotSpies(), turn()));
    await act(() => vi.advanceTimersByTimeAsync(10 * 60_000));
    expect(asked).toHaveLength(1);
  });

  it('asks only while the tab is in sight, and again when it comes back', async () => {
    visibility = 'hidden';
    const view = render(card(slotSpies(), turn()));
    view.rerender(card(slotSpies(), turn({ callId: 'call-2' })));
    await settle();
    expect(asked).toEqual([]);
    show('visible');
    await settle();
    expect(asked).toHaveLength(1);
    // The browser closed by itself three minutes later.
    answer = noBrowser;
    show('hidden');
    show('visible');
    await settle();
    expect(line('Chiuso')).toBeTruthy();
    expect(picture()).toBeNull();
  });

  it.each([
    ['the server fails', () => Promise.resolve(new Response('', { status: 502 }))],
    ['the network fails', () => Promise.reject(new Error('offline'))],
    ['the answer is no picture', () => Promise.resolve(new Response('[]', { status: 200 }))],
  ])('shows the card without a picture or an empty box when %s', async (_, failing) => {
    thread.isRunning = true;
    const view = render(card(slotSpies(), turn()));
    await settle();
    answer = failing;
    view.rerender(card(slotSpies(), turn({ callId: 'call-2' })));
    await settle();
    expect(picture()).toBeNull();
    expect(document.querySelector('.aspect-video')).toBeNull();
    expect(line('Sta leggendo it.wikipedia.org')).toBeTruthy();
    expect(revoked).toEqual(made);
  });

  it('drops a picture that does not draw', async () => {
    render(card(slotSpies(), turn()));
    await settle();
    fireEvent.error(screen.getByRole('img'));
    expect(picture()).toBeNull();
    expect(document.querySelector('.aspect-video')).toBeNull();
  });

  it('cuts the picture from the top of a 16:9 frame', async () => {
    render(card(slotSpies(), turn()));
    await settle();
    expect(picture()?.className).toContain('aspect-video');
    expect(picture()?.className).toContain('object-cover');
    expect(picture()?.className).toContain('object-top');
  });

  it('drops the late answer of the conversation it left and shows none of it', async () => {
    const view = render(card(slotSpies(), turn()));
    await settle();
    let late: (value: Response) => void = () => undefined;
    answer = () =>
      new Promise((resolve) => {
        late = resolve;
      });
    view.rerender(card(slotSpies(), turn(), 'conv-2'));
    expect(picture()).toBeNull();
    const first = late;
    view.rerender(card(slotSpies(), turn(), 'conv-3'));
    expect(signals[1]?.aborted).toBe(true);
    await act(async () => {
      first(await jpeg());
    });
    await settle();
    expect(picture()).toBeNull();
    expect(made).toHaveLength(1);
    view.unmount();
    expect(revoked).toEqual(['blob:0']);
  });

  it('leaks no object URL under a double mount', async () => {
    const view = render(<StrictMode>{card(slotSpies(), turn())}</StrictMode>);
    await settle();
    expect(picture()).not.toBeNull();
    view.unmount();
    expect(revoked.slice().sort()).toEqual(made.slice().sort());
  });
});
