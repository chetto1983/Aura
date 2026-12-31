import { StrictMode } from 'react';
import { act, fireEvent, render, screen, waitFor } from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import i18n from '../i18n/i18n';
import { SidePanelContext, type SidePanelSlot } from '../shell/sidePanelContext';
import { FakeEventSource } from '../test/fakeEventSource';
import { idleHands } from '../test/idleHands';
import {
  AURAS,
  button,
  DESKTOP,
  NOTICE,
  openView,
  openViewInControl,
  PHONE,
  picture,
  stage,
  who,
  words,
} from '../test/browserLiveView';
import {
  dropStream,
  finger,
  frame,
  line,
  meet,
  refused,
  resizeSpace,
  settlePosts,
  show,
  stubLiveBrowser,
} from '../test/liveBrowser';
import { BrowserLiveView } from './BrowserLiveView';

// How a view of the browser ends, for good or for a while, and what it says to the server and to the
// chat beside it.

let live: ReturnType<typeof stubLiveBrowser>;

function open(kind = PHONE, session = 'portal') {
  const view = openView(kind, session);
  live = view.live;
  return view;
}

async function openInControl(kind = PHONE) {
  const view = await openViewInControl(kind);
  live = view.live;
  return view;
}

beforeEach(async () => {
  localStorage.clear();
  await i18n.changeLanguage('it');
});

afterEach(async () => {
  vi.restoreAllMocks();
  vi.useRealTimers();
  vi.unstubAllGlobals();
  await i18n.changeLanguage('en');
});

describe('leaving', () => {
  const GIVEN_BACK = { route: 'view', body: { leave: true } };

  it('X gives the page back in one word that outlives the page, before the view goes', async () => {
    const { onClose, unmount } = await openInControl();
    onClose.mockImplementation(() => {
      expect(live.posts.at(-1)).toEqual(GIVEN_BACK);
    });
    fireEvent.click(button('Chiudi il navigatore'));
    expect(onClose).toHaveBeenCalledOnce();
    unmount();
    await settlePosts();
    expect(live.posts.slice(1)).toEqual([GIVEN_BACK]);
    expect(live.kept).toEqual(['view']);
    expect(live.viewers).toEqual(['viewer-1', 'viewer-1']);
  });

  it('gives it back too when something else takes the place of the view', async () => {
    const { unmount } = await openInControl();
    unmount();
    await settlePosts();
    expect(live.posts.slice(1)).toEqual([GIVEN_BACK]);
  });

  it('says nothing when the page is only put away, and may come back', async () => {
    await openInControl();
    show('hidden');
    window.dispatchEvent(new Event('pagehide'));
    window.dispatchEvent(new Event('beforeunload'));
    await settlePosts();
    expect(live.posts).toHaveLength(1);
  });

  it('sends what was typed first, then leaves', async () => {
    await openInControl();
    let answer: (response: Response) => void = () => undefined;
    live.reply.mockImplementationOnce(
      () =>
        new Promise<Response>((resolve) => {
          answer = resolve;
        }),
    );
    fireEvent.paste(stage(), { clipboardData: { getData: () => 'casa' } });
    fireEvent.click(button('Chiudi il navigatore'));
    await settlePosts();
    expect(live.posts).toHaveLength(2);
    answer(new Response(null, { status: 204 }));
    await settlePosts();
    expect(live.posts).toHaveLength(4);
    expect(live.sent('input')).toHaveLength(8);
    expect(live.posts.at(-1)).toEqual(GIVEN_BACK);
  });

  it('X on a view that never began, or that nobody can answer, only closes it', async () => {
    const { onClose } = open();
    fireEvent.click(button('Chiudi il navigatore'));
    await settlePosts();
    expect(onClose).toHaveBeenCalledOnce();
    expect(live.posts).toEqual([]);
  });

  it('X on a view whose line dropped does not leave the page waiting for it', async () => {
    const { onClose } = await openInControl();
    dropStream();
    fireEvent.click(button('Chiudi il navigatore'));
    await settlePosts();
    expect(onClose).toHaveBeenCalledOnce();
    expect(live.posts.at(-1)).toEqual(GIVEN_BACK);
  });

  it('under StrictMode the view gives nothing back before it has begun', async () => {
    live = stubLiveBrowser(PHONE);
    const { unmount } = render(
      <StrictMode>
        <BrowserLiveView session="portal" onClose={vi.fn()} />
      </StrictMode>,
    );
    frame();
    await settlePosts();
    expect(live.posts).toEqual([]);
    unmount();
    await settlePosts();
    expect(live.posts).toEqual([GIVEN_BACK]);
  });

  it.each([
    ['stream_closed', 'Aura ha chiuso il navigatore.'],
    ['no_such_session', 'Aura ha chiuso il navigatore.'],
    ['stream_unreachable', 'Aura ha chiuso il navigatore.'],
    ['taken_over', "Aperto in un'altra finestra."],
    ['invalid_session', 'Collegamento interrotto.'],
  ])('says in words why it ended: %s', async (reason, said) => {
    show('visible');
    await openInControl();
    line({ type: 'relay_error', reason });
    expect(FakeEventSource.instances.at(-1)?.closed).toBe(true);
    expect(words()).toBe(said);
    expect(screen.queryByRole('button', { name: /Riconsegna|Prendi/ })).toBeNull();
  });

  it('says that the connection dropped', () => {
    open();
    expect(words()).toBe('Mi collego al navigatore…');
    frame();
    expect(words()).toBe('');
    dropStream();
    expect(words()).toBe('Collegamento interrotto.');
  });

  it('ends when input finds another window in its place', async () => {
    await openInControl();
    live.reply.mockImplementation(() => refused('no_live_view'));
    finger(picture(), 'pointerDown', 10, 10);
    await waitFor(() => {
      expect(words()).toBe("Aperto in un'altra finestra.");
    });
  });
});

describe('a line that drops', () => {
  const streams = () => FakeEventSource.instances;

  it('finds the page as it was, still in the person’s hands, when they come back', async () => {
    await openInControl();
    show('hidden');
    dropStream();
    expect(streams()).toHaveLength(1);
    show('visible');
    expect(streams()).toHaveLength(2);
    expect(words()).toBe('Mi collego al navigatore…');
    meet(true);
    frame(360);
    expect(words()).toBe('');
    expect(button('Riconsegna')).toBeTruthy();
    finger(picture(), 'pointerDown', 10, 10);
    await settlePosts();
    // Its posts are the new viewer's, and control was never asked for again.
    expect(live.viewers.at(-1)).toBe('viewer-2');
    expect(live.sent('control')).toEqual([{ held: true }]);
  });

  // The person went on at the computer meanwhile: only a press takes the page from there.
  it('names the viewer it was when it comes back by itself, and nobody when it is asked', async () => {
    const path = '/api/browser/sessions/portal/stream';
    await openInControl();
    show('hidden');
    dropStream();
    show('visible');
    expect(streams().at(-1)?.url).toBe(`${path}?after=viewer-1`);
    line({ type: 'relay_error', reason: 'taken_over' });
    expect(words()).toBe("Aperto in un'altra finestra.");
    fireEvent.click(button('Riportalo qui'));
    expect(streams().at(-1)?.url).toBe(path);
    meet(true, 'viewer-9');
    frame(360);
    show('hidden');
    show('visible');
    dropStream();
    expect(streams().at(-1)?.url).toBe(`${path}?after=viewer-9`);
  });

  it('also when the phone tells of it only after it came back', async () => {
    await openInControl();
    show('hidden');
    show('visible');
    dropStream();
    expect(streams()).toHaveLength(2);
    // Once: the next one is for the person to ask.
    dropStream();
    expect(streams()).toHaveLength(2);
    expect(words()).toBe('Collegamento interrotto.');
  });

  it('comes back once for each time the person does', async () => {
    await openInControl();
    for (let times = 1; times <= 3; times += 1) {
      show('hidden');
      dropStream();
      show('visible');
      expect(streams()).toHaveLength(times + 1);
      meet(true);
      frame(360);
    }
    expect(button('Riconsegna')).toBeTruthy();
  });

  it('is with Aura when they came back too late', async () => {
    await openInControl();
    show('hidden');
    dropStream();
    show('visible');
    meet(false);
    frame(1280);
    expect(who()).toBe(AURAS);
  });

  it('offers to try again where the page is in sight, and does', async () => {
    await openInControl();
    dropStream();
    expect(words()).toBe('Collegamento interrotto.');
    fireEvent.click(button('Riprova'));
    expect(streams()).toHaveLength(2);
    expect(screen.queryByRole('button', { name: 'Riprova' })).toBeNull();
    meet(true);
    frame(360);
    expect(button('Riconsegna')).toBeTruthy();
  });

  it('takes the page back from another window only when asked', async () => {
    await openInControl();
    line({ type: 'relay_error', reason: 'taken_over' });
    show('hidden');
    show('visible');
    expect(streams()).toHaveLength(1);
    fireEvent.click(button('Riportalo qui'));
    expect(streams()).toHaveLength(2);
    meet(true);
    frame(360);
    expect(button('Riconsegna')).toBeTruthy();
  });

  it('offers nothing when Aura closed the browser', async () => {
    await openInControl();
    line({ type: 'relay_error', reason: 'stream_closed' });
    show('hidden');
    show('visible');
    expect(streams()).toHaveLength(1);
    expect(screen.queryByRole('button', { name: /Riprova|Riportalo/ })).toBeNull();
  });

  it('asks again for the page’s size, and forgets what the old line left unsaid', async () => {
    vi.useFakeTimers();
    localStorage.setItem(NOTICE, 'seen');
    open();
    resizeSpace(360, 676);
    act(() => {
      vi.advanceTimersByTime(150);
    });
    frame(360);
    await settlePosts();
    live.reply.mockImplementation(() => new Promise<Response>(() => undefined));
    fireEvent.click(button('Prendi il controllo'));
    await settlePosts();
    dropStream();
    fireEvent.click(button('Riprova'));
    live.reply.mockImplementation(() => new Response(null, { status: 204 }));
    frame(360);
    await settlePosts();
    expect(live.sent('view')).toHaveLength(2);
    // The press before had no answer, and the button is there to press again.
    fireEvent.click(button('Prendi il controllo'));
    await settlePosts();
    expect(button('Riconsegna')).toBeTruthy();
  });

  it('gives the private sign-in back to its person without a word', async () => {
    open(PHONE, 'chatgpt-0123456789abcdef01234567');
    frame();
    await settlePosts();
    show('hidden');
    dropStream();
    show('visible');
    frame();
    expect(who()).not.toBe(AURAS);
    await settlePosts();
    expect(live.sent('control')).toEqual([{ held: true }, { held: true }]);
    expect(screen.getByText('Il controllo è tuo')).toBeTruthy();
  });
});

describe('what gets lost on the way', () => {
  const LOST = 'Parte del testo non è arrivata.';
  const down = () => new Response(null, { status: 503 });

  it('says so of what was typed, until the person touches the page again', async () => {
    await openInControl();
    live.reply.mockImplementationOnce(down);
    fireEvent.paste(stage(), { clipboardData: { getData: () => 'ca' } });
    // Pressed before anybody could know: the page may have been sent half a word.
    finger(picture(), 'pointerDown', 10, 10);
    finger(picture(), 'pointerUp', 10, 10);
    await settlePosts();
    expect(words()).toBe(LOST);
    fireEvent.paste(stage(), { clipboardData: { getData: () => 'sa' } });
    await settlePosts();
    expect(words()).toBe(LOST);
    expect(button('Riconsegna')).toBeTruthy();
    finger(picture(), 'pointerDown', 10, 10);
    expect(words()).toBe('');
  });

  it('says nothing of a finger', async () => {
    await openInControl();
    live.reply.mockImplementation(down);
    finger(picture(), 'pointerDown', 10, 10);
    finger(picture(), 'pointerUp', 10, 10);
    await settlePosts();
    expect(words()).toBe('');
  });
});

describe('who does not see the page', () => {
  it.each([PHONE, DESKTOP])('hears whose it is at every change, %o', async (kind) => {
    open(kind);
    expect(who()).toBe('');
    const said = screen.getByRole('status');
    frame();
    expect(who()).toBe(AURAS);
    localStorage.setItem(NOTICE, 'seen');
    fireEvent.click(button('Prendi il controllo'));
    await settlePosts();
    expect(who()).toBe('Il controllo è tuo');
    meet(false);
    expect(who()).toBe(AURAS);
    dropStream();
    expect(who()).toBe('');
    // One element from the start: words that come together with theirs are often not read.
    expect(screen.getByRole('status')).toBe(said);
  });

  it('keeps the focus in the view when the button they pressed goes away', async () => {
    await openInControl(DESKTOP);
    button('Riconsegna ad Aura').focus();
    fireEvent.click(button('Riconsegna ad Aura'));
    expect(document.activeElement).toBe(screen.getByRole('region', { name: 'Navigatore' }));
    await settlePosts();
    expect(document.activeElement).toBe(screen.getByRole('region', { name: 'Navigatore' }));
  });
});

describe('what the chat beside it hears', () => {
  const PENDING = () => new Promise<Response>(() => undefined);

  async function besideTheChat() {
    localStorage.setItem(NOTICE, 'seen');
    live = stubLiveBrowser(PHONE);
    const slot = {
      shownSession: 'portal',
      openBrowser: vi.fn(),
      autoOpenBrowser: vi.fn(),
      openArtifact: vi.fn(),
      sendToChat: vi.fn(() => true),
      ...idleHands(),
    } satisfies SidePanelSlot;
    const view = render(<BrowserLiveView session="portal" onClose={vi.fn()} />, {
      wrapper: ({ children }) => (
        <SidePanelContext.Provider value={slot}>{children}</SidePanelContext.Provider>
      ),
    });
    frame(360);
    fireEvent.click(button('Prendi il controllo'));
    await screen.findByRole('button', { name: 'Riconsegna' });
    return { ...view, slot };
  }

  it('hears of the control and of the hand-back when the server has said so, once', async () => {
    const { slot } = await besideTheChat();
    expect(slot.browserDriven.mock.lastCall).toEqual(['portal', true]);
    let answer: (response: Response) => void = () => undefined;
    live.reply.mockImplementationOnce(
      () =>
        new Promise<Response>((resolve) => {
          answer = resolve;
        }),
    );
    const press = button('Riconsegna');
    fireEvent.click(press);
    fireEvent.click(press);
    await settlePosts();
    expect(slot.handBack).not.toHaveBeenCalled();
    expect(slot.browserDriven.mock.lastCall).toEqual(['portal', true]);
    answer(new Response(null, { status: 204 }));
    await settlePosts();
    expect(slot.handBack).toHaveBeenCalledExactlyOnceWith('portal');
    expect(slot.browserDriven.mock.lastCall).toEqual(['portal', false]);
    expect(live.sent('control')).toEqual([{ held: true }, { held: false }]);
  });

  it('hears of no hand-back that never got there', async () => {
    const { slot } = await besideTheChat();
    live.reply.mockImplementation(() => new Response(null, { status: 503 }));
    fireEvent.click(button('Riconsegna'));
    await settlePosts();
    expect(slot.handBack).not.toHaveBeenCalled();
    expect(slot.browserDriven.mock.lastCall).toEqual(['portal', true]);
  });

  it('hears of a hand-back that the view did not live to see answered', async () => {
    const { slot, unmount } = await besideTheChat();
    const answers: ((response: Response) => void)[] = [];
    live.reply.mockImplementation(() => new Promise((resolve) => answers.push(resolve)));
    fireEvent.click(button('Riconsegna'));
    fireEvent.click(button('Chiudi il navigatore'));
    unmount();
    answers.shift()?.(new Response(null, { status: 204 }));
    await settlePosts();
    expect(slot.handBack).toHaveBeenCalledExactlyOnceWith('portal');
  });

  it('hears of a hand-back whose answer was lost with the line, from the next one', async () => {
    const { slot } = await besideTheChat();
    live.reply.mockImplementation(PENDING);
    fireEvent.click(button('Riconsegna'));
    show('hidden');
    dropStream();
    show('visible');
    meet(false);
    await settlePosts();
    expect(slot.handBack).toHaveBeenCalledExactlyOnceWith('portal');
  });

  it('hears that the page is still in the person’s hands when the hand-back was lost', async () => {
    const { slot } = await besideTheChat();
    live.reply.mockImplementation(PENDING);
    fireEvent.click(button('Riconsegna'));
    show('hidden');
    dropStream();
    show('visible');
    meet(true);
    frame(360);
    await settlePosts();
    expect(slot.handBack).not.toHaveBeenCalled();
    expect(button('Riconsegna')).toBeTruthy();
  });

  it('hears of X that the page is free, when it is, and of no hand-back', async () => {
    const { slot, unmount } = await besideTheChat();
    let answer: (response: Response) => void = () => undefined;
    live.reply.mockImplementationOnce(
      () =>
        new Promise<Response>((resolve) => {
          answer = resolve;
        }),
    );
    fireEvent.click(button('Chiudi il navigatore'));
    unmount();
    await settlePosts();
    expect(slot.browserLeft).not.toHaveBeenCalled();
    answer(new Response(null, { status: 204 }));
    await settlePosts();
    expect(slot.browserLeft).toHaveBeenCalledExactlyOnceWith('portal');
    expect(slot.handBack).not.toHaveBeenCalled();
  });
});
