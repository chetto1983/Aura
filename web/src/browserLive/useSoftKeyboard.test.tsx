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
} from '../test/browserLiveView';
import {
  finger,
  frame,
  layOut,
  line,
  refused,
  resizeSpace,
  settlePosts,
} from '../test/liveBrowser';
import { FILLER } from './softKeyboard';

const SEARCH = { x: 20, y: 60, width: 300, height: 40, kind: 'search' };
const EMAIL = { x: 20, y: 500, width: 300, height: 40, kind: 'email' };
const PASSWORD = { x: 20, y: 560, width: 300, height: 40, kind: 'password' };
const FRAME = { x: 0, y: 200, width: 360, height: 300, kind: 'frame' };

type Field = typeof SEARCH;
const fields = (focused: Field | null, ...editable: Field[]) => {
  line({ type: 'fields', focused, editable });
};

const hidden = (type: string) => {
  const input = stage().querySelector<HTMLInputElement>(`input[type=${type}]`);
  if (input === null) throw new Error(`no hidden ${type} field`);
  return input;
};
const text = () => hidden('text');
const password = () => hidden('password');
const keyboardButton = () => screen.queryByRole('button', { name: 'Mostra tastiera' });

/** A whole tap, as Chrome tells it: the finger, then the click that a cancelled press still makes. */
const tap = (x: number, y: number) => {
  finger(picture(), 'pointerDown', x, y);
  finger(picture(), 'pointerUp', x, y);
  fireEvent.click(picture(), { clientX: x, clientY: y });
};
const tapOn = (field: Field) => {
  tap(field.x + 30, field.y + 20);
};
/** What the phone's keyboard leaves in the field. */
const write = (input: HTMLInputElement, value: string, isComposing = false) => {
  input.value = value;
  fireEvent.input(input, { isComposing });
};

let live: Awaited<ReturnType<typeof openViewInControl>>['live'];
const typed = async () => {
  await settlePosts();
  return live
    .sent('input')
    .filter((body) => body.type === 'input_keyboard' && body.eventType === 'keyDown')
    .map((body) => body.text ?? body.key)
    .join('');
};

beforeEach(async () => {
  localStorage.clear();
  await i18n.changeLanguage('it');
});

afterEach(async () => {
  vi.useRealTimers();
  vi.restoreAllMocks();
  vi.unstubAllGlobals();
  await i18n.changeLanguage('en');
});

describe('a tap', () => {
  beforeEach(async () => {
    ({ live } = await openViewInControl());
    fields(null, SEARCH, EMAIL, PASSWORD);
  });

  it('on a field focuses the hidden one inside the tap, with the right keyboard, and taps the page once', async () => {
    let inside: Element | null = null;
    const heard = () => {
      inside = document.activeElement;
    };
    document.addEventListener('click', heard, { once: true });
    tapOn(EMAIL);
    expect(inside).toBe(text());
    expect(text().getAttribute('inputmode')).toBe('email');
    expect(text().getAttribute('enterkeyhint')).toBe('go');
    await settlePosts();
    expect(live.sent('input').map((body) => body.eventType)).toEqual(['touchStart', 'touchEnd']);
  });

  it('on a password takes the field that shows and keeps nothing', () => {
    tapOn(PASSWORD);
    expect(document.activeElement).toBe(password());
    expect(password().getAttribute('autocomplete')).toBe('one-time-code');
    expect(text().getAttribute('autocomplete')).toBeNull();
  });

  it('elsewhere opens nothing, and puts the keyboard away', () => {
    tap(180, 300);
    expect(document.activeElement).toBe(stage());
    tapOn(SEARCH);
    expect(document.activeElement).toBe(text());
    tap(180, 300);
    expect(document.activeElement).toBe(stage());
    expect(text().disabled).toBe(true);
    expect(text().value).toBe('');
  });

  it('of a mouse opens nothing', () => {
    fireEvent.pointerDown(picture(), { pointerType: 'mouse' });
    fireEvent.click(picture(), { clientX: 50, clientY: 80 });
    expect(document.activeElement).toBe(stage());
  });

  it('on the same field again, after the phone put its keyboard away, asks for it again', () => {
    tapOn(SEARCH);
    const heard: string[] = [];
    for (const type of ['blur', 'focus'])
      text().addEventListener(type, () => {
        heard.push(type);
      });
    tapOn(SEARCH);
    expect(heard).toEqual(['blur', 'focus']);
    expect(document.activeElement).toBe(text());
  });

  it('that makes a field appear opens the keyboard when the page says so', () => {
    fields(null);
    tap(300, 30);
    expect(document.activeElement).toBe(stage());
    fields(SEARCH, SEARCH);
    expect(document.activeElement).toBe(text());

    tap(180, 300);
    expect(document.activeElement).toBe(stage());
    fields(EMAIL, EMAIL);
    expect(document.activeElement).toBe(text());
  });

  it('never opens it later for a field that had the focus, a frame, or a page that moves on alone', () => {
    fields(SEARCH, SEARCH);
    tap(180, 300);
    fields({ ...SEARCH, y: 90 }, { ...SEARCH, y: 90 });
    expect(document.activeElement).toBe(stage());

    fields(null);
    tap(180, 300);
    fields(FRAME);
    expect(document.activeElement).toBe(stage());

    fields(null);
    const now = performance.now();
    vi.spyOn(performance, 'now').mockReturnValue(now + 1600);
    fields(SEARCH, SEARCH);
    expect(document.activeElement).toBe(stage());
  });
});

describe('the page’s focus', () => {
  beforeEach(async () => {
    ({ live } = await openViewInControl());
    fields(null, SEARCH, EMAIL, PASSWORD);
  });

  it('takes the keyboard with it to the next field, and away when it leaves them', () => {
    tapOn(EMAIL);
    fields(EMAIL, SEARCH, EMAIL, PASSWORD);
    fields(PASSWORD, SEARCH, EMAIL, PASSWORD);
    expect(document.activeElement).toBe(password());
    expect(text().disabled).toBe(true);
    fields(null, SEARCH);
    expect(document.activeElement).toBe(stage());
  });

  it('may be read before the tap reached the page: that says nothing yet', () => {
    tapOn(EMAIL);
    fields(null, SEARCH, EMAIL);
    expect(document.activeElement).toBe(text());
    const now = performance.now();
    vi.spyOn(performance, 'now').mockReturnValue(now + 1600);
    fields(null, SEARCH);
    expect(document.activeElement).toBe(stage());
  });

  it('is not taken for the new one when it was read before the tap on another field', () => {
    tapOn(EMAIL);
    fields(EMAIL, SEARCH, EMAIL, PASSWORD);
    tapOn(PASSWORD);
    fields(EMAIL, EMAIL, PASSWORD);
    expect(document.activeElement).toBe(password());
    fields(PASSWORD, EMAIL, PASSWORD);
    fields(EMAIL, EMAIL, PASSWORD);
    expect(document.activeElement).toBe(text());
  });

  it('takes the keyboard away at once from a field that had it before the last tap', () => {
    fields(EMAIL, EMAIL);
    tapOn(EMAIL);
    fields(null);
    expect(document.activeElement).toBe(stage());
  });

  it('keeps the keyboard when the page cannot be read for a while', () => {
    tapOn(EMAIL);
    line({ type: 'fields' });
    expect(document.activeElement).toBe(text());
  });
});

describe('the keyboard button', () => {
  it('is back with every new control, until the fields are told again', async () => {
    const view = await openViewInControl();
    fields(null, SEARCH);
    view.live.reply.mockImplementationOnce(() => refused('not_in_control'));
    tap(180, 300);
    await waitFor(() => {
      expect(who()).toBe(AURAS);
    });
    fireEvent.click(button('Prendi il controllo'));
    await screen.findByRole('button', { name: 'Riconsegna' });
    expect(keyboardButton()).not.toBeNull();
  });

  it('is there only with no word of the fields, or with the focus in another site’s frame', async () => {
    await openViewInControl();
    expect(keyboardButton()).not.toBeNull();
    fields(null, SEARCH);
    expect(keyboardButton()).toBeNull();
    fields(SEARCH, SEARCH);
    expect(keyboardButton()).toBeNull();
    fields(FRAME, SEARCH);
    expect(keyboardButton()).not.toBeNull();
    fields(null);
    expect(keyboardButton()).toBeNull();
    line({ type: 'fields' });
    expect(keyboardButton()).not.toBeNull();
  });

  it('is not there when the fields are heard before the answer to "Prendi il controllo"', async () => {
    localStorage.setItem(NOTICE, 'seen');
    const view = openView();
    frame(360);
    view.live.reply.mockImplementationOnce(() => {
      fields(null, SEARCH);
      return new Response(null, { status: 204 });
    });
    fireEvent.click(button('Prendi il controllo'));
    await screen.findByRole('button', { name: 'Riconsegna' });
    expect(keyboardButton()).toBeNull();
  });

  it('opens and closes the keyboard, and a tap in the frame leaves it as it is', async () => {
    await openViewInControl();
    fields(FRAME, SEARCH);
    tap(180, 300);
    expect(document.activeElement).toBe(stage());
    fireEvent.click(button('Mostra tastiera'));
    expect(document.activeElement).toBe(text());
    expect(button('Mostra tastiera').getAttribute('aria-pressed')).toBe('true');
    tap(180, 320);
    expect(document.activeElement).toBe(text());
    fields(null, SEARCH);
    expect(document.activeElement).toBe(text());
    fireEvent.click(button('Mostra tastiera'));
    expect(document.activeElement).toBe(stage());
    expect(keyboardButton()).toBeNull();
  });

  it('is not there without a finger, or without control', async () => {
    const watching = openView();
    frame(360);
    expect(keyboardButton()).toBeNull();
    watching.unmount();
    await openViewInControl({ desktop: false, touch: false });
    expect(keyboardButton()).toBeNull();
  });
});

describe('typing', () => {
  beforeEach(async () => {
    ({ live } = await openViewInControl());
    fields(null, SEARCH, PASSWORD);
  });

  it('sends letters as they are composed, a suggestion, an accent and a deletion', async () => {
    tapOn(SEARCH);
    for (const value of ['l', 'la', 'lam']) write(text(), FILLER + value, true);
    expect(await typed()).toBe('lam');
    write(text(), `${FILLER}Lambretta `, true);
    expect(await typed()).toBe('lamBackspaceBackspaceBackspaceLambretta ');
    write(text(), `${FILLER}Lambretta perche`);
    write(text(), `${FILLER}Lambretta perché`);
    write(text(), `${FILLER}Lambretta perch`);
    expect((await typed()).split('Lambretta ')[1]).toBe('percheBackspaceéBackspace');
  });

  it('sends Backspace for a field where nothing was typed, for as long as it is held', async () => {
    tapOn(SEARCH);
    for (let i = 0; i < 40; i += 1) write(text(), text().value.slice(0, -1));
    expect(await typed()).toBe('Backspace'.repeat(40));
    expect(text().value).toBe(FILLER);
  });

  it('sends Enter as a key, and forgets what was typed before it', async () => {
    tapOn(SEARCH);
    write(text(), `${FILLER}ab`);
    fireEvent.keyDown(text(), { key: 'Enter', code: 'Enter', keyCode: 13 });
    fireEvent.keyUp(text(), { key: 'Enter', code: 'Enter', keyCode: 13 });
    expect(await typed()).toBe('ab\r');
    expect(live.sent('input').at(-1)).toMatchObject({ eventType: 'keyUp', key: 'Enter' });
    expect(text().value).toBe(FILLER);
  });

  it('keeps nothing of a password, typed or filled in by the phone', async () => {
    tapOn(PASSWORD);
    write(password(), `${FILLER}S`);
    expect(password().value).toBe(FILLER);
    write(password(), `${FILLER}3`);
    write(password(), 'Segreta 1');
    expect(password().value).toBe(FILLER);
    expect(await typed()).toBe('S3Segreta 1');
    expect(document.body.innerHTML).not.toContain('Segreta');
  });

  it('starts afresh in a field that has grown long, but never under a word being composed', async () => {
    tapOn(SEARCH);
    const long = FILLER + 'a'.repeat(300);
    write(text(), long, true);
    expect(text().value).toBe(long);
    write(text(), `${long} `);
    expect(text().value).toBe(FILLER);
    await vi.waitFor(async () => {
      expect(await typed()).toBe(`${'a'.repeat(300)} `);
    });
  });

  it('leaves the letters of an attached keyboard to the field, and sends its other keys', async () => {
    tapOn(SEARCH);
    expect(fireEvent.keyDown(text(), { key: 'a', code: 'KeyA', keyCode: 65 })).toBe(true);
    expect(fireEvent.keyDown(text(), { key: 'Backspace', keyCode: 8 })).toBe(true);
    expect(fireEvent.keyDown(text(), { key: 'v', keyCode: 86, ctrlKey: true })).toBe(true);
    expect(fireEvent.keyDown(text(), { key: '@', keyCode: 81, ctrlKey: true, altKey: true })).toBe(
      true,
    );
    expect(fireEvent.keyDown(text(), { key: 'Unidentified', keyCode: 229 })).toBe(true);
    expect(await typed()).toBe('');
    expect(fireEvent.keyDown(text(), { key: 'ArrowLeft', keyCode: 37 })).toBe(false);
    expect(fireEvent.keyDown(text(), { key: 'a', keyCode: 65, ctrlKey: true })).toBe(false);
    expect(await typed()).toBe('ArrowLefta');
  });

  it('pastes once', async () => {
    tapOn(SEARCH);
    fireEvent.paste(text(), { clipboardData: { getData: () => 'ab' } });
    expect(await typed()).toBe('ab');
  });
});

describe('the page above the keyboard', () => {
  beforeEach(async () => {
    vi.useFakeTimers();
    localStorage.setItem(NOTICE, 'seen');
    ({ live } = openView());
    frame(360);
    layOut(picture(), 360, 676);
    resizeSpace(360, 676);
    act(() => {
      vi.advanceTimersByTime(150);
    });
    fireEvent.click(button('Prendi il controllo'));
    await settlePosts();
    fields(null, SEARCH, EMAIL, PASSWORD);
  });
  const moved = () => stage().style.transform;
  const settle = async () => {
    act(() => {
      vi.advanceTimersByTime(150);
    });
    await settlePosts();
  };

  it('keeps its size and moves up only as far as the field needs, then back', async () => {
    tapOn(EMAIL);
    expect(moved()).toBe('');
    resizeSpace(360, 340);
    // The field ends at 540, and stands 8 above the keyboard.
    expect(moved()).toBe('translateY(-208px)');
    expect(stage().style.height).toBe('676px');
    await settle();
    expect(moved()).toBe('translateY(-208px)');
    expect(live.sent('view')).toHaveLength(1);
    resizeSpace(360, 676);
    expect(moved()).toBe('');
  });

  it('stays where it is for a field in sight, and follows the focus to one that is not', () => {
    tapOn(SEARCH);
    resizeSpace(360, 340);
    expect(moved()).toBe('');
    fields(EMAIL, SEARCH, EMAIL, PASSWORD);
    expect(moved()).toBe('translateY(-208px)');
    fields(PASSWORD, SEARCH, EMAIL, PASSWORD);
    expect(moved()).toBe('translateY(-268px)');
    fields(EMAIL, SEARCH, EMAIL, PASSWORD);
    expect(moved()).toBe('translateY(-268px)');
  });

  it('shows where the finger was in a field taller than what is left', () => {
    const letter = { x: 0, y: 40, width: 360, height: 600, kind: 'multiline' };
    fields(null, letter);
    tap(100, 500);
    resizeSpace(360, 340);
    expect(moved()).toBe('translateY(-184px)');
  });

  it('goes away by itself when it was opened on nothing', () => {
    const wait = (ms: number) => {
      act(() => {
        vi.advanceTimersByTime(ms);
      });
    };
    tapOn(EMAIL);
    wait(1499);
    expect(document.activeElement).toBe(text());
    wait(1);
    expect(document.activeElement).toBe(stage());

    tapOn(EMAIL);
    fields(EMAIL, EMAIL);
    wait(5000);
    expect(document.activeElement).toBe(text());

    line({ type: 'fields' });
    tap(180, 300);
    fireEvent.click(button('Mostra tastiera'));
    wait(5000);
    expect(document.activeElement).toBe(text());
  });

  // On a slow line the tap is still on its way: the page cannot have said yet where its focus is.
  it('stays under the fingers of somebody who types before the page has answered', () => {
    const wait = (ms: number) => {
      act(() => {
        vi.advanceTimersByTime(ms);
      });
    };
    tapOn(EMAIL);
    wait(1000);
    write(text(), `${FILLER}a`);
    wait(5000);
    expect(document.activeElement).toBe(text());
    // Put away and opened again on nothing, it goes as it did before.
    fields(null, EMAIL);
    expect(document.activeElement).toBe(stage());
    tapOn(EMAIL);
    wait(1500);
    expect(document.activeElement).toBe(stage());

    tapOn(EMAIL);
    fireEvent.keyDown(text(), { key: 'ArrowLeft', code: 'ArrowLeft', keyCode: 37 });
    wait(5000);
    expect(document.activeElement).toBe(text());
  });

  it('gives the keyboard up when the phone puts it away with a key of its own', () => {
    tapOn(EMAIL);
    resizeSpace(360, 340);
    resizeSpace(360, 676);
    expect(document.activeElement).toBe(stage());
    tapOn(EMAIL);
    expect(document.activeElement).toBe(text());
  });

  it('is back in its place, with the keyboard away, once it is handed back', async () => {
    tapOn(EMAIL);
    resizeSpace(360, 340);
    write(text(), `${FILLER}abc`);
    fireEvent.click(button('Riconsegna'));
    await settlePosts();
    expect(document.activeElement?.tagName).not.toBe('INPUT');
    expect(text().value).toBe('');
    expect(moved()).toBe('');
    expect(keyboardButton()).toBeNull();
    fireEvent.click(button('Prendi il controllo'));
    await settlePosts();
    expect(keyboardButton()).not.toBeNull();
  });
});

describe('a keyboard on a desktop', () => {
  it('still types on the page itself', async () => {
    ({ live } = await openViewInControl(DESKTOP));
    expect(document.activeElement).toBe(stage());
    fireEvent.keyDown(stage(), { key: 'a', code: 'KeyA', keyCode: 65 });
    fireEvent.keyUp(stage(), { key: 'a', code: 'KeyA', keyCode: 65 });
    expect(await typed()).toBe('a');
    expect(keyboardButton()).toBeNull();
  });
});
