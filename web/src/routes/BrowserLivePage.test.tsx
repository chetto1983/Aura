import { fireEvent, render, screen, waitFor } from '@testing-library/react';
import { MemoryRouter, Route, Routes } from 'react-router';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import '../i18n/i18n';
import { FakeEventSource } from '../test/fakeEventSource';
import { frame, layOut, line, stubLiveBrowser } from '../test/liveBrowser';
import { BrowserLivePage } from './BrowserLivePage';

let live: ReturnType<typeof stubLiveBrowser>;

function renderPage() {
  render(
    <MemoryRouter initialEntries={['/browser/login']}>
      <Routes>
        <Route path="/" element={<p>the chat</p>} />
        <Route path="/browser/:session" element={<BrowserLivePage />} />
      </Routes>
    </MemoryRouter>,
  );
}

const stage = () => screen.getByRole('application', { name: 'Browser page' });

/** The page in the person's hands: before that nothing they do reaches it. */
async function renderInControl() {
  localStorage.setItem('aura.browser.control-notice', 'seen');
  renderPage();
  frame();
  fireEvent.click(screen.getByRole('button', { name: 'Take control' }));
  await screen.findByRole('button', { name: 'Hand back to Aura' });
}

beforeEach(() => {
  localStorage.clear();
  live = stubLiveBrowser({ desktop: true, touch: false });
});

afterEach(() => {
  vi.restoreAllMocks();
  vi.unstubAllGlobals();
});

describe('BrowserLivePage', () => {
  it("streams the caller's own session and shows the page and its site", () => {
    renderPage();
    expect(FakeEventSource.instances.map((source) => source.url)).toEqual([
      '/api/browser/sessions/login/stream',
    ]);
    expect(screen.getByRole('status').textContent).toMatch(/connecting/i);

    frame();
    line({ type: 'url', url: 'https://portal.test/login' });
    expect(screen.getByRole('img').getAttribute('src')).toBe('data:image/jpeg;base64,AAAA');
    expect(screen.getByText('portal.test')).toBeTruthy();
    expect(screen.getByRole('status').textContent).toBe('');
  });

  it('sends a click at page coordinates and keys with their real keyCode, in order', async () => {
    await renderInControl();
    const img = screen.getByRole('img');
    layOut(img, 640, 360);

    fireEvent.mouseDown(img, { clientX: 320, clientY: 180, button: 0 });
    fireEvent.mouseUp(img, { clientX: 320, clientY: 180, button: 0 });
    expect(document.activeElement).toBe(stage());
    fireEvent.keyDown(stage(), { key: '.', code: 'Period', keyCode: 190 });
    fireEvent.keyUp(stage(), { key: '.', code: 'Period', keyCode: 190 });
    fireEvent.wheel(img, { clientX: 320, clientY: 180, deltaY: 120 });

    await waitFor(() => {
      expect(live.sent('input')).toHaveLength(5);
    });
    expect(live.sent('input')).toEqual([
      expect.objectContaining({
        type: 'input_mouse',
        eventType: 'mousePressed',
        x: 640,
        y: 360,
        button: 'left',
      }),
      expect.objectContaining({ type: 'input_mouse', eventType: 'mouseReleased', x: 640, y: 360 }),
      expect.objectContaining({
        type: 'input_keyboard',
        eventType: 'keyDown',
        key: '.',
        windowsVirtualKeyCode: 190,
        text: '.',
      }),
      expect.objectContaining({
        type: 'input_keyboard',
        eventType: 'keyUp',
        key: '.',
        windowsVirtualKeyCode: 190,
      }),
      expect.objectContaining({ eventType: 'mouseWheel', x: 640, y: 360, deltaY: 120 }),
    ]);
  });

  it('types soft-keyboard text once, never also as a bubbled key event', async () => {
    await renderInControl();
    const soft = screen.getByRole('textbox', { name: 'Type into the page' });
    fireEvent.keyDown(soft, { key: 'x', keyCode: 229 });
    fireEvent.input(soft, { target: { value: 'x' } });
    fireEvent.keyDown(soft, { key: 'Enter', code: 'Enter', keyCode: 13 });

    await waitFor(() => {
      expect(live.sent('input')).toHaveLength(3);
    });
    expect(live.sent('input').map((e) => [e.eventType, e.key])).toEqual([
      ['keyDown', 'x'],
      ['keyUp', 'x'],
      ['keyDown', 'Enter'],
    ]);
  });

  it('pastes text as typed characters', async () => {
    await renderInControl();
    fireEvent.paste(stage(), { clipboardData: { getData: () => 'ab' } });
    await waitFor(() => {
      expect(live.sent('input')).toHaveLength(4);
    });
    expect(
      live
        .sent('input')
        .filter((e) => e.eventType === 'keyDown')
        .map((e) => e.text),
    ).toEqual(['a', 'b']);
  });

  it('sends nothing before the first frame', () => {
    renderPage();
    fireEvent.keyDown(stage(), { key: 'a', code: 'KeyA', keyCode: 65 });
    expect(live.posts).toEqual([]);
  });

  it('closes its window, and goes to the chat where the browser does not let it', () => {
    const close = vi.spyOn(window, 'close').mockImplementation(() => undefined);
    vi.stubGlobal('closed', true);
    renderPage();
    fireEvent.click(screen.getByRole('button', { name: 'Close the browser' }));
    expect(close).toHaveBeenCalledOnce();
    expect(screen.queryByText('the chat')).toBeNull();
    vi.stubGlobal('closed', false);
    fireEvent.click(screen.getByRole('button', { name: 'Close the browser' }));
    expect(screen.getByText('the chat')).toBeTruthy();
  });
});
