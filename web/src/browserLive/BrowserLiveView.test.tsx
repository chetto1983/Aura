import { StrictMode } from 'react';
import { act, fireEvent, render, screen, waitFor } from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import i18n from '../i18n/i18n';
import { FakeEventSource } from '../test/fakeEventSource';
import {
  dropStream,
  finger,
  frame,
  layOut,
  line,
  refused,
  resizeSpace,
  settlePosts,
  stubLiveBrowser,
} from '../test/liveBrowser';
import { BrowserLiveView } from './BrowserLiveView';

const PHONE = { desktop: false, touch: true };
const DESKTOP = { desktop: true, touch: false };
const NOTICE = 'aura.browser.control-notice';

let live: ReturnType<typeof stubLiveBrowser>;

function open(kind = PHONE, session = 'portal') {
  live = stubLiveBrowser(kind);
  const onClose = vi.fn();
  const view = render(<BrowserLiveView session={session} onClose={onClose} />);
  return { ...view, onClose };
}

const stage = () => screen.getByRole('application');
const picture = () => screen.getByRole('img');
const button = (name: string) => screen.getByRole('button', { name });
const events = () => live.sent('input').map((body) => body.eventType);

/** Opens the view on a device that knows the notice and takes control. */
async function openInControl(kind = PHONE) {
  localStorage.setItem(NOTICE, 'seen');
  const view = open(kind);
  frame(360);
  layOut(picture(), 360, 676);
  fireEvent.click(button('Prendi il controllo'));
  await screen.findByRole('button', { name: /^Riconsegna/ });
  return view;
}

beforeEach(async () => {
  localStorage.clear();
  await i18n.changeLanguage('it');
});

afterEach(async () => {
  vi.useRealTimers();
  vi.unstubAllGlobals();
  await i18n.changeLanguage('en');
});

describe('Aura in control', () => {
  it('takes nothing from a finger, a mouse, a wheel or a key, and says who works', async () => {
    open();
    frame();
    layOut(picture(), 360, 676);
    expect(screen.getByText('Lavora Aura')).toBeTruthy();
    expect(button('Prendi il controllo')).toBeTruthy();

    finger(picture(), 'pointerDown', 100, 100);
    finger(picture(), 'pointerMove', 100, 50);
    finger(picture(), 'pointerUp', 100, 50);
    fireEvent.mouseDown(picture(), { clientX: 10, clientY: 10 });
    fireEvent.mouseUp(picture(), { clientX: 10, clientY: 10 });
    fireEvent.wheel(picture(), { clientX: 10, clientY: 10, deltaY: 100 });
    fireEvent.keyDown(stage(), { key: 'a', code: 'KeyA', keyCode: 65 });
    fireEvent.paste(stage(), { clipboardData: { getData: () => 'ab' } });
    await settlePosts();
    expect(live.posts).toEqual([]);
  });

  it('shows the site without www, and neither the session nor a warning', () => {
    open();
    line({ type: 'url', url: 'https://www.wikipedia.org/wiki/Lambretta?x=1' });
    frame();
    expect(screen.getByRole('heading', { name: 'Navigatore' })).toBeTruthy();
    expect(screen.getByText('wikipedia.org')).toBeTruthy();
    expect(document.body.textContent).not.toMatch(/portal|sandbox|modello/);
  });

  it('shows the same words and one button on a desktop', () => {
    open(DESKTOP);
    frame();
    expect(screen.getByRole('heading', { name: 'Lavora Aura' })).toBeTruthy();
    expect(button('Prendi il controllo')).toBeTruthy();
    expect(screen.queryByRole('button', { name: 'Mostra tastiera' })).toBeNull();
  });
});

describe('taking control', () => {
  it('says once where the typed text goes, and "Ho capito" takes control', async () => {
    open();
    frame();
    fireEvent.click(button('Prendi il controllo'));
    expect(screen.getByText(/Quello che scrivi va alla pagina, non al modello/)).toBeTruthy();
    expect(live.posts).toEqual([]);
    fireEvent.click(button('Ho capito'));
    expect(await screen.findByRole('button', { name: 'Riconsegna' })).toBeTruthy();
    expect(live.sent('control')).toEqual([{ held: true }]);
    expect(screen.queryByText('Lavora Aura')).toBeNull();
  });

  it('takes control at once the second time on the same device', async () => {
    const first = open();
    frame();
    fireEvent.click(button('Prendi il controllo'));
    fireEvent.click(button('Ho capito'));
    await screen.findByRole('button', { name: 'Riconsegna' });
    first.unmount();

    open();
    frame();
    fireEvent.click(button('Prendi il controllo'));
    expect(screen.queryByRole('dialog')).toBeNull();
    expect(await screen.findByRole('button', { name: 'Riconsegna' })).toBeTruthy();
  });

  it('leaving the notice takes nothing, and it comes back', () => {
    open();
    frame();
    fireEvent.click(button('Prendi il controllo'));
    fireEvent.keyDown(screen.getByRole('dialog'), { key: 'Escape' });
    expect(screen.queryByRole('dialog')).toBeNull();
    expect(live.posts).toEqual([]);
    fireEvent.click(button('Prendi il controllo'));
    expect(screen.getByRole('dialog')).toBeTruthy();
  });

  it('shows the notice again, and works, where storage is blocked', async () => {
    open();
    vi.stubGlobal('localStorage', {
      getItem: () => {
        throw new DOMException('denied', 'SecurityError');
      },
      setItem: () => {
        throw new DOMException('denied', 'SecurityError');
      },
    });
    frame();
    fireEvent.click(button('Prendi il controllo'));
    fireEvent.click(button('Ho capito'));
    fireEvent.click(await screen.findByRole('button', { name: 'Riconsegna' }));
    fireEvent.click(await screen.findByRole('button', { name: 'Prendi il controllo' }));
    expect(screen.getByRole('dialog')).toBeTruthy();
  });

  it('stays with Aura when the server does not give it', async () => {
    localStorage.setItem(NOTICE, 'seen');
    open();
    live.reply.mockReturnValue(new Response(null, { status: 503 }));
    frame();
    fireEvent.click(button('Prendi il controllo'));
    await settlePosts();
    expect(screen.getByText('Lavora Aura')).toBeTruthy();
    expect(button('Prendi il controllo').hasAttribute('disabled')).toBe(false);
  });

  it('opens the private sign-in already in control, once live, with nobody to hand it to', async () => {
    open(PHONE, 'chatgpt-0123456789abcdef01234567');
    await settlePosts();
    expect(live.posts).toEqual([]);
    frame();
    expect(screen.queryByText('Lavora Aura')).toBeNull();
    await settlePosts();
    frame();
    expect(live.sent('control')).toEqual([{ held: true }]);
    expect(screen.getByText('Il controllo è tuo')).toBeTruthy();
    expect(screen.queryByRole('button', { name: /Riconsegna/ })).toBeNull();
    layOut(picture(), 360, 676);
    finger(picture(), 'pointerDown', 10, 10);
    await settlePosts();
    expect(events()).toEqual(['touchStart']);
  });

  it('lets the private sign-in be taken by hand when it was refused', async () => {
    live = stubLiveBrowser(PHONE);
    live.reply.mockReturnValueOnce(new Response(null, { status: 503 }));
    render(<BrowserLiveView session="chatgpt-0123456789abcdef01234567" onClose={vi.fn()} />);
    frame();
    fireEvent.click(await screen.findByRole('button', { name: 'Prendi il controllo' }));
    expect(screen.getByRole('dialog')).toBeTruthy();
  });
});

describe('the person in control', () => {
  it('has the site, a place for the way back, and "Riconsegna"', async () => {
    await openInControl();
    line({ type: 'url', url: 'https://www.it.wikipedia.org/' });
    expect(screen.getByRole('heading', { name: 'it.wikipedia.org' })).toBeTruthy();
    expect(document.querySelector('[data-slot="browser-back"]')).not.toBeNull();
    expect(screen.queryByText('Lavora Aura')).toBeNull();
    fireEvent.click(button('Riconsegna'));
    expect(await screen.findByText('Lavora Aura')).toBeTruthy();
    expect(live.sent('control')).toEqual([{ held: true }, { held: false }]);
  });

  it('reads "Riconsegna ad Aura" on a desktop, under its own title', async () => {
    await openInControl(DESKTOP);
    expect(screen.getByRole('heading', { name: 'Il controllo è tuo' })).toBeTruthy();
    expect(button('Riconsegna ad Aura')).toBeTruthy();
  });

  it('keeps control when the server does not take it back', async () => {
    await openInControl();
    live.reply.mockReturnValue(new Response(null, { status: 503 }));
    fireEvent.click(button('Riconsegna'));
    await settlePosts();
    expect(button('Riconsegna')).toBeTruthy();
  });

  it('gives it back without closing when the server says it is not in control', async () => {
    await openInControl();
    live.reply.mockImplementation(() => refused('not_in_control'));
    finger(picture(), 'pointerDown', 10, 10);
    expect(await screen.findByText('Lavora Aura')).toBeTruthy();
    expect(screen.queryByRole('status')).toBeNull();
  });

  it('sends a drag as a touch at page coordinates, and cancels the browser’s own mouse events', async () => {
    await openInControl();
    frame(360);
    layOut(picture(), 720, 1352);
    expect(finger(picture(), 'pointerDown', 360, 1200)).toBe(false);
    await settlePosts();
    finger(picture(), 'pointerMove', 360, 1000);
    await settlePosts();
    finger(picture(), 'pointerUp', 360, 1000);
    await settlePosts();
    const drag = live.sent('input');
    expect(drag).toMatchObject([
      { type: 'input_touch', eventType: 'touchStart', touchPoints: [{ x: 180, y: 600, id: 0 }] },
      { type: 'input_touch', eventType: 'touchMove', touchPoints: [{ x: 180, y: 500, id: 0 }] },
      { type: 'input_touch', eventType: 'touchEnd', touchPoints: [] },
    ]);
    // The finger's own clock, which the relay plays the drag by.
    const times = drag.map((event) => event.at as number);
    expect(times.every(Number.isInteger)).toBe(true);
    expect(times).toEqual([...times].sort((a, b) => a - b));
  });

  it('replaces a move still waiting, and the end never overtakes it', async () => {
    await openInControl();
    let answer: (response: Response) => void = () => undefined;
    live.reply.mockImplementationOnce(
      () =>
        new Promise<Response>((resolve) => {
          answer = resolve;
        }),
    );
    finger(picture(), 'pointerDown', 100, 600);
    for (let y = 590; y >= 300; y -= 10) finger(picture(), 'pointerMove', 100, y);
    finger(picture(), 'pointerUp', 100, 300);
    await settlePosts();
    expect(events()).toEqual(['touchStart']);
    answer(new Response(null, { status: 204 }));
    await settlePosts();
    expect(events()).toEqual(['touchStart', 'touchMove', 'touchEnd']);
    expect(live.sent('input')[1]?.touchPoints).toEqual([{ x: 100, y: 300, id: 0 }]);
  });

  it('cancels a touch the system takes away', async () => {
    await openInControl();
    finger(picture(), 'pointerDown', 100, 600);
    finger(picture(), 'pointerCancel', 0, 0);
    await settlePosts();
    expect(events()).toEqual(['touchStart', 'touchCancel']);
  });

  it('holds a finger that leaves the picture at its edge', async () => {
    await openInControl();
    finger(picture(), 'pointerDown', 100, 600);
    finger(stage(), 'pointerMove', -40, 900);
    finger(stage(), 'pointerUp', -40, 900);
    await settlePosts();
    expect(live.sent('input')[1]?.touchPoints).toEqual([{ x: 0, y: 676, id: 0 }]);
    expect(events()).toEqual(['touchStart', 'touchMove', 'touchEnd']);
  });

  it('sends a pinch, and one finger lifted ends the touch for both', async () => {
    await openInControl();
    finger(picture(), 'pointerDown', 100, 300, 1);
    finger(picture(), 'pointerDown', 200, 300, 2);
    finger(picture(), 'pointerDown', 300, 300, 3);
    await settlePosts();
    finger(picture(), 'pointerMove', 250, 300, 2);
    await settlePosts();
    finger(picture(), 'pointerUp', 250, 300, 2);
    // The finger that stays must not turn into a tap where it happens to be lifted.
    finger(picture(), 'pointerMove', 110, 310, 1);
    finger(picture(), 'pointerUp', 110, 310, 1);
    finger(picture(), 'pointerUp', 300, 300, 3);
    finger(picture(), 'pointerDown', 50, 50, 4);
    await settlePosts();
    expect(live.sent('input')).toMatchObject([
      { eventType: 'touchStart', touchPoints: [{ x: 100, y: 300, id: 0 }] },
      {
        eventType: 'touchStart',
        touchPoints: [
          { x: 100, y: 300, id: 0 },
          { x: 200, y: 300, id: 1 },
        ],
      },
      {
        eventType: 'touchMove',
        touchPoints: [
          { x: 100, y: 300, id: 0 },
          { x: 250, y: 300, id: 1 },
        ],
      },
      { eventType: 'touchEnd', touchPoints: [] },
      { eventType: 'touchStart', touchPoints: [{ x: 50, y: 50, id: 0 }] },
    ]);
  });

  it('lifts a finger still down before handing back, and forgets it', async () => {
    await openInControl();
    finger(picture(), 'pointerDown', 100, 600);
    fireEvent.click(button('Riconsegna'));
    await screen.findByText('Lavora Aura');
    expect(live.posts.slice(-3)).toEqual([
      { route: 'input', body: expect.objectContaining({ eventType: 'touchStart' }) as unknown },
      {
        route: 'input',
        body: expect.objectContaining({ eventType: 'touchCancel', touchPoints: [] }) as unknown,
      },
      { route: 'control', body: { held: false } },
    ]);
    fireEvent.click(button('Prendi il controllo'));
    await screen.findByRole('button', { name: 'Riconsegna' });
    finger(picture(), 'pointerMove', 100, 500);
    finger(picture(), 'pointerUp', 100, 500);
    await settlePosts();
    expect(events()).toEqual(['touchStart', 'touchCancel']);
  });
});

describe('the page’s size', () => {
  beforeEach(() => {
    vi.useFakeTimers();
  });
  const settle = async () => {
    act(() => {
      vi.advanceTimersByTime(150);
    });
    await settlePosts();
  };

  it('is the phone’s from the moment the view is live, once it stops changing', async () => {
    open();
    resizeSpace(411.4, 800.2);
    await settle();
    expect(live.posts).toEqual([]);
    frame();
    await settlePosts();
    expect(live.sent('view')).toEqual([{ width: 411, height: 799, touch: true }]);

    resizeSpace(800, 360);
    act(() => {
      vi.advanceTimersByTime(149);
    });
    resizeSpace(800, 340);
    await settle();
    expect(live.sent('view').slice(1)).toEqual([{ width: 800, height: 340, touch: true }]);
    expect(live.sent('control')).toEqual([]);
  });

  it('is asked for once under StrictMode', async () => {
    live = stubLiveBrowser(PHONE);
    render(
      <StrictMode>
        <BrowserLiveView session="portal" onClose={vi.fn()} />
      </StrictMode>,
    );
    resizeSpace(360, 676);
    await settle();
    frame();
    await settlePosts();
    expect(live.sent('view')).toEqual([{ width: 360, height: 676, touch: true }]);
  });

  it('follows the panel on a desktop only in control', async () => {
    localStorage.setItem(NOTICE, 'seen');
    open(DESKTOP);
    resizeSpace(700, 900);
    await settle();
    frame();
    resizeSpace(720, 900);
    await settle();
    expect(live.posts).toEqual([]);

    fireEvent.click(button('Prendi il controllo'));
    await settlePosts();
    resizeSpace(1600, 900);
    await settle();
    expect(live.sent('view')).toEqual([
      { width: 720, height: 900, touch: false },
      { width: 1280, height: 720, touch: false },
    ]);

    fireEvent.click(button('Riconsegna ad Aura'));
    await settlePosts();
    expect(live.sent('view').at(-1)).toEqual({ reset: true });
    resizeSpace(900, 900);
    await settle();
    expect(live.sent('view')).toHaveLength(3);
  });

  it('stays the phone’s when the page is handed back and the view stays open', async () => {
    localStorage.setItem(NOTICE, 'seen');
    open();
    resizeSpace(360, 676);
    await settle();
    frame(360);
    fireEvent.click(button('Prendi il controllo'));
    await settlePosts();
    fireEvent.click(button('Riconsegna'));
    await settlePosts();
    expect(live.sent('view')).toEqual([{ width: 360, height: 676, touch: true }]);
  });

  it('does not change with the keyboard, and the stage keeps its height', async () => {
    localStorage.setItem(NOTICE, 'seen');
    open();
    resizeSpace(360, 676);
    await settle();
    frame(360);
    fireEvent.click(button('Prendi il controllo'));
    await settlePosts();
    fireEvent.click(button('Mostra tastiera'));
    expect(document.activeElement?.tagName).toBe('INPUT');
    resizeSpace(360, 340);
    await settle();
    expect(stage().style.height).toBe('676px');
    expect(live.sent('view')).toHaveLength(1);

    // The keyboard goes: the same size again, nothing to ask.
    resizeSpace(360, 676);
    await settle();
    expect(live.sent('view')).toHaveLength(1);

    // The phone is turned: a new width is a new size, keyboard or not.
    resizeSpace(780, 200);
    await settle();
    expect(live.sent('view').at(-1)).toEqual({ width: 780, height: 240, touch: true });
  });

  it('a size that is refused says nothing', async () => {
    open();
    live.reply.mockImplementation(() => refused('no_live_view'));
    resizeSpace(360, 676);
    await settle();
    frame();
    await settlePosts();
    expect(live.sent('view')).toHaveLength(1);
    expect(screen.queryByRole('status')).toBeNull();
    expect(screen.getByText('Lavora Aura')).toBeTruthy();
  });

  it('only the last of the sizes that wait is asked for', async () => {
    let answer: (response: Response) => void = () => undefined;
    open();
    live.reply.mockImplementationOnce(
      () =>
        new Promise<Response>((resolve) => {
          answer = resolve;
        }),
    );
    frame();
    for (const width of [400, 500, 600]) {
      resizeSpace(width, 676);
      await settle();
    }
    answer(new Response(null, { status: 204 }));
    await settlePosts();
    expect(live.sent('view').map((body) => body.width)).toEqual([400, 600]);
  });
});

describe('leaving', () => {
  it('X gives the page its size back and releases control before the stream closes', async () => {
    const { onClose } = await openInControl();
    onClose.mockImplementation(() => {
      expect(FakeEventSource.instances.at(-1)?.closed).toBe(false);
    });
    fireEvent.click(button('Chiudi il navigatore'));
    expect(onClose).toHaveBeenCalledOnce();
    await settlePosts();
    expect(live.posts.slice(-2)).toEqual([
      { route: 'view', body: { reset: true } },
      { route: 'control', body: { held: false } },
    ]);
  });

  it('X on a view that has ended only closes it', async () => {
    const { onClose } = open();
    frame();
    dropStream();
    fireEvent.click(button('Chiudi il navigatore'));
    await settlePosts();
    expect(onClose).toHaveBeenCalledOnce();
    expect(live.posts).toEqual([]);
  });

  it.each([
    ['stream_closed', 'Aura ha chiuso il navigatore.'],
    ['no_such_session', 'Aura ha chiuso il navigatore.'],
    ['stream_unreachable', 'Aura ha chiuso il navigatore.'],
    ['taken_over', 'Aperto in un’altra finestra.'],
    ['invalid_session', 'Collegamento interrotto.'],
  ])('says in words why it ended: %s', async (reason, words) => {
    await openInControl();
    line({ type: 'relay_error', reason });
    expect(FakeEventSource.instances.at(-1)?.closed).toBe(true);
    expect(screen.getByRole('status').textContent).toBe(words);
    expect(screen.queryByRole('button', { name: /Riconsegna|Prendi/ })).toBeNull();
  });

  it('says that the connection dropped', () => {
    open();
    expect(screen.getByRole('status').textContent).toBe('Mi collego al navigatore…');
    frame();
    expect(screen.queryByRole('status')).toBeNull();
    dropStream();
    expect(screen.getByRole('status').textContent).toBe('Collegamento interrotto.');
  });

  it('ends when input finds another window in its place', async () => {
    await openInControl();
    live.reply.mockImplementation(() => refused('no_live_view'));
    finger(picture(), 'pointerDown', 10, 10);
    await waitFor(() => {
      expect(screen.getByRole('status').textContent).toBe('Aperto in un’altra finestra.');
    });
  });
});
