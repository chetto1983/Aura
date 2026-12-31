import { createEvent, fireEvent, render, screen } from '@testing-library/react';
import { useRef } from 'react';
import { afterEach, beforeEach, expect, it, vi } from 'vitest';
import { useKeepTyping } from './useKeepTyping';

function Page() {
  const frame = useRef<HTMLIFrameElement>(null);
  const watch = useKeepTyping(frame);
  return (
    <>
      <input aria-label="Titolo" />
      <button type="button">Scarica</button>
      <iframe ref={frame} title="foglio" onLoad={watch} />
    </>
  );
}

function typeIn(field: HTMLElement) {
  field.focus();
  fireEvent.keyDown(field, { key: 'a' });
}

function open() {
  render(<Page />);
  const frame = screen.getByTitle<HTMLIFrameElement>('foglio');
  fireEvent.load(frame);
  // What a browser does when something in the frame takes the focus.
  const takeFocus = () => {
    frame.focus();
    fireEvent(window, createEvent('blur', window));
    expect(document.activeElement).toBe(frame);
    vi.runAllTimers();
  };
  return { frame, takeFocus, title: screen.getByLabelText('Titolo') };
}

const windowFocus = vi.fn();
beforeEach(() => {
  vi.useFakeTimers();
  vi.stubGlobal('focus', windowFocus.mockClear());
});
afterEach(() => {
  vi.useRealTimers();
  vi.unstubAllGlobals();
});

it('gives the keyboard back to the field a person is typing in when the app takes it', () => {
  const { takeFocus, title } = open();
  typeIn(title);
  takeFocus();
  expect(document.activeElement).toBe(title);
  // The page's own window first: without it the letters go on to the app.
  expect(windowFocus).toHaveBeenCalledTimes(1);
  // An app takes it more than once while it starts.
  takeFocus();
  expect(document.activeElement).toBe(title);
});

it('knows the field a person was already in when the app came on the page', () => {
  const before = document.createElement('input');
  document.body.append(before);
  before.focus();
  const { takeFocus } = open();
  takeFocus();
  expect(document.activeElement).toBe(before);
  before.remove();
});

it('leaves the keyboard to the app a person has pressed in', () => {
  const { frame, takeFocus, title } = open();
  typeIn(title);
  if (frame.contentWindow === null) throw new Error('no frame window');
  fireEvent.pointerDown(frame.contentWindow);
  takeFocus();
  expect(document.activeElement).toBe(frame);
  // Back in the field, that press is spent.
  typeIn(title);
  takeFocus();
  expect(document.activeElement).toBe(title);
});

it('leaves the keyboard to the app reached with Tab, forwards or back', () => {
  const { frame, takeFocus, title } = open();
  typeIn(title);
  fireEvent.keyDown(title, { key: 'Tab' });
  takeFocus();
  expect(document.activeElement).toBe(frame);
});

it('leaves the keyboard to the app when nobody was typing', () => {
  const { frame, takeFocus } = open();
  screen.getByRole('button', { name: 'Scarica' }).focus();
  takeFocus();
  expect(document.activeElement).toBe(frame);
});

it('does nothing when the person goes to another window', () => {
  const { title } = open();
  typeIn(title);
  fireEvent(window, createEvent('blur', window));
  vi.runAllTimers();
  expect(windowFocus).not.toHaveBeenCalled();
  expect(document.activeElement).toBe(title);
});
