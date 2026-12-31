import { act, fireEvent, screen, waitFor } from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import i18n from '../i18n/i18n';
import {
  AURAS,
  button,
  DESKTOP,
  NOTICE,
  openView,
  openViewInControl,
  picture,
  stage,
  who,
  words,
} from '../test/browserLiveView';
import { finger, fingerAt, frame, refused, resizeSpace, settlePosts } from '../test/liveBrowser';

const accepted = () => new Response(null, { status: 204 });
const cutOff = () => Promise.reject(new TypeError('Failed to fetch'));
const settleSize = async () => {
  act(() => {
    vi.advanceTimersByTime(150);
  });
  await settlePosts();
};

beforeEach(async () => {
  localStorage.clear();
  await i18n.changeLanguage('it');
});

afterEach(async () => {
  vi.useRealTimers();
  vi.unstubAllGlobals();
  await i18n.changeLanguage('en');
});

describe('the keyboard field', () => {
  const field = () =>
    screen.getByRole<HTMLInputElement>('textbox', { name: 'Scrivi nella pagina' });

  it('is no place for the focus when the notice closes, or for anything but its button', async () => {
    openView();
    frame(360);
    fireEvent.click(button('Prendi il controllo'));
    fireEvent.click(button('Ho capito'));
    await screen.findByRole('button', { name: 'Riconsegna' });
    expect(document.activeElement).not.toBe(field());
    field().focus();
    expect(document.activeElement).not.toBe(field());

    fireEvent.click(button('Mostra tastiera'));
    expect(document.activeElement).toBe(field());
    act(() => {
      stage().focus();
    });
    field().focus();
    expect(document.activeElement).toBe(stage());
  });

  it('gives the keyboard back with the page', async () => {
    await openViewInControl();
    fireEvent.click(button('Mostra tastiera'));
    fireEvent.click(button('Riconsegna'));
    await waitFor(() => {
      expect(who()).toBe(AURAS);
    });
    expect(document.activeElement).not.toBe(field());
  });
});

describe('the finger’s pace', () => {
  it('is the time each move took, and a rest before one is not part of it', async () => {
    const { live } = await openViewInControl();
    fingerAt(1000, picture(), 'pointerDown', 100, 600);
    await settlePosts();
    fingerAt(1900, picture(), 'pointerMove', 100, 590);
    await settlePosts();
    fingerAt(1916.4, picture(), 'pointerMove', 100, 580);
    await settlePosts();
    fingerAt(2036, picture(), 'pointerUp', 100, 580);
    await settlePosts();
    expect(live.sent('input').map((body) => [body.eventType, body.took])).toEqual([
      ['touchStart', 0],
      ['touchMove', 50],
      ['touchMove', 16],
      ['touchEnd', 120],
    ]);
  });

  it('adds up in a move that takes the place of others', async () => {
    const { live } = await openViewInControl();
    fingerAt(1000, picture(), 'pointerDown', 100, 600);
    for (let i = 1; i <= 7; i += 1)
      fingerAt(1000 + i * 16, picture(), 'pointerMove', 100, 600 - i * 10);
    await settlePosts();
    expect(live.sent('input')).toMatchObject([
      { eventType: 'touchStart' },
      { eventType: 'touchMove', touchPoints: [{ x: 100, y: 530 }], took: 112 },
    ]);
  });
});

describe('a post the network lost', () => {
  const kinds = (live: { sent: (route: string) => Record<string, unknown>[] }) =>
    live.sent('input').map((body) => body.eventType);

  it.each(['pointerUp', 'pointerCancel'] as const)(
    'says once more that the finger is up, and only that: %s',
    async (up) => {
      const { live } = await openViewInControl();
      finger(picture(), 'pointerDown', 100, 600);
      await settlePosts();
      live.reply.mockImplementationOnce(cutOff);
      finger(picture(), up, 100, 600);
      await settlePosts();
      const end = up === 'pointerUp' ? 'touchEnd' : 'touchCancel';
      expect(kinds(live)).toEqual(['touchStart', end, end]);
      fireEvent.click(button('Riconsegna'));
      await waitFor(() => {
        expect(who()).toBe(AURAS);
      });
      expect(kinds(live)).toHaveLength(3);
    },
  );

  it('sends the end of a touch again without the keys it was lost with', async () => {
    const { live } = await openViewInControl();
    finger(picture(), 'pointerDown', 100, 600);
    fireEvent.keyDown(stage(), { key: 'a', code: 'KeyA', keyCode: 65 });
    finger(picture(), 'pointerUp', 100, 600);
    fireEvent.keyUp(stage(), { key: 'a', code: 'KeyA', keyCode: 65 });
    live.reply.mockImplementationOnce(cutOff);
    await settlePosts();
    expect(kinds(live)).toEqual(['touchStart', 'keyDown', 'touchEnd', 'keyUp', 'touchEnd']);
  });

  it('leaves a finger that could not be lifted to the hand-back', async () => {
    const { live } = await openViewInControl();
    finger(picture(), 'pointerDown', 100, 600);
    await settlePosts();
    live.reply.mockImplementationOnce(cutOff).mockImplementationOnce(cutOff);
    finger(picture(), 'pointerUp', 100, 600);
    await settlePosts();
    fireEvent.click(button('Riconsegna'));
    await waitFor(() => {
      expect(who()).toBe(AURAS);
    });
    expect(kinds(live)).toEqual(['touchStart', 'touchEnd', 'touchEnd', 'touchCancel']);
  });

  it('lifts nothing at the end of a touch that arrived', async () => {
    const { live } = await openViewInControl();
    finger(picture(), 'pointerDown', 100, 600);
    finger(picture(), 'pointerUp', 100, 600);
    await settlePosts();
    fireEvent.click(button('Riconsegna'));
    await waitFor(() => {
      expect(who()).toBe(AURAS);
    });
    expect(live.sent('input').map((body) => body.eventType)).toEqual(['touchStart', 'touchEnd']);
  });

  it('knows a new finger from the one whose end has just arrived', async () => {
    const { live } = await openViewInControl();
    finger(picture(), 'pointerDown', 100, 600);
    finger(picture(), 'pointerUp', 100, 600);
    finger(picture(), 'pointerDown', 100, 300);
    await settlePosts();
    fireEvent.click(button('Riconsegna'));
    await waitFor(() => {
      expect(who()).toBe(AURAS);
    });
    expect(live.sent('input').at(-1)?.eventType).toBe('touchCancel');
  });

  it('asks for control once more, so that the view says who has it', async () => {
    localStorage.setItem(NOTICE, 'seen');
    const { live } = openView();
    frame(360);
    live.reply.mockImplementationOnce(cutOff);
    fireEvent.click(button('Prendi il controllo'));
    expect(await screen.findByRole('button', { name: 'Riconsegna' })).toBeTruthy();
    expect(live.sent('control')).toEqual([{ held: true }, { held: true }]);

    live.reply.mockImplementation(cutOff);
    fireEvent.click(button('Riconsegna'));
    await settlePosts();
    expect(live.sent('control').slice(2)).toEqual([{ held: false }, { held: false }]);
    expect(button('Riconsegna')).toBeTruthy();
    expect(words()).toBe('Il comando non è arrivato. Riprova.');
    live.reply.mockImplementation(accepted);
    // Something else gets there: the words are about a line that works again.
    fireEvent.keyDown(stage(), { key: 'a', code: 'KeyA', keyCode: 65 });
    await settlePosts();
    expect(words()).toBe('');
    fireEvent.click(button('Riconsegna'));
    expect(words()).toBe('');
    await settlePosts();
    expect(button('Prendi il controllo')).toBeTruthy();
  });

  it('types nothing twice, in one post or in many', async () => {
    const { live } = await openViewInControl();
    live.reply.mockImplementationOnce(cutOff);
    fireEvent.keyDown(stage(), { key: 'a', code: 'KeyA', keyCode: 65 });
    await settlePosts();
    expect(live.sent('input')).toHaveLength(1);
    fireEvent.keyUp(stage(), { key: 'a', code: 'KeyA', keyCode: 65 });
    fireEvent.paste(stage(), { clipboardData: { getData: () => 'bcd' } });
    live.reply.mockImplementationOnce(cutOff);
    await settlePosts();
    expect(live.sent('input')).toHaveLength(8);
  });

  it('asks for the page’s size once more, and again when the space next changes', async () => {
    vi.useFakeTimers();
    const { live } = openView();
    frame(1280);
    live.reply.mockImplementationOnce(cutOff);
    resizeSpace(360, 676);
    await settleSize();
    expect(live.sent('view')).toHaveLength(2);
    resizeSpace(360, 676);
    await settleSize();
    expect(live.sent('view')).toHaveLength(2);

    live.reply.mockImplementation(() => new Response(null, { status: 502 }));
    resizeSpace(400, 676);
    await settleSize();
    expect(live.sent('view').slice(2)).toMatchObject([{ width: 400 }, { width: 400 }]);
    live.reply.mockImplementation(accepted);
    resizeSpace(400, 676);
    await settleSize();
    expect(live.sent('view').slice(4)).toMatchObject([{ width: 400 }]);
  });

  it('gives the page its size back when the one it asked for may have arrived', async () => {
    vi.useFakeTimers();
    localStorage.setItem(NOTICE, 'seen');
    const { live } = openView(DESKTOP);
    resizeSpace(700, 900);
    await settleSize();
    frame(1280);
    live.reply.mockImplementation((post) => (post.route === 'view' ? cutOff() : accepted()));
    fireEvent.click(button('Prendi il controllo'));
    await settlePosts();
    live.reply.mockImplementation(accepted);
    fireEvent.click(button('Riconsegna ad Aura'));
    await settlePosts();
    expect(live.sent('view').at(-1)).toEqual({ reset: true });
  });

  it('asks once for a size that is refused', async () => {
    vi.useFakeTimers();
    const { live } = openView();
    live.reply.mockImplementation(() => refused('no_live_view'));
    frame(1280);
    resizeSpace(360, 676);
    await settleSize();
    expect(live.sent('view')).toHaveLength(1);
  });
});
