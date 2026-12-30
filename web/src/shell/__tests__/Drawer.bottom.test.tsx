import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { act, fireEvent, render, screen, waitFor } from '@testing-library/react';
import { lazy, Suspense, useState } from 'react';
import '../../i18n/i18n';
import { Drawer, type DrawerCloseIntent } from '../Drawer';
import { closeRequest, liveWatchers, stubCloseWatcher } from './closeWatcherStub';

// The sheet: a Drawer from the bottom, closed by dragging it down.

const HEIGHT = 400;

beforeEach(() => {
  vi.useFakeTimers({ toFake: ['Date'] });
  stubCloseWatcher();
  vi.spyOn(HTMLElement.prototype, 'offsetHeight', 'get').mockReturnValue(HEIGHT);
});

afterEach(() => {
  vi.useRealTimers();
  vi.restoreAllMocks();
  vi.unstubAllGlobals();
});

function mount() {
  const onClose = vi.fn<(intent?: DrawerCloseIntent) => void>();
  render(
    <Drawer open side="bottom" title="Altro" onClose={onClose}>
      <button type="button">row</button>
      <input aria-label="search" />
    </Drawer>,
  );
  return onClose;
}

const handle = () => screen.getByTestId('sheet-handle');
const content = () => screen.getByTestId('sheet-content');

/** A drag from y=100 to `y`, its two moves `ms` apart. */
function drag(target: Element, y: number, ms: number, x = 0) {
  const at = (clientY: number, clientX = 100) => [{ clientX, clientY }];
  fireEvent.touchStart(target, { touches: at(100) });
  fireEvent.touchMove(target, { touches: at(100 + (y - 100) / 2, 100 + x / 2) });
  vi.advanceTimersByTime(ms);
  fireEvent.touchMove(target, { touches: at(y, 100 + x) });
  fireEvent.touchEnd(target, { touches: [], changedTouches: at(y, 100 + x) });
}

describe('Drawer — a sheet from the bottom', () => {
  it('is as high as its content, up to 85% of the page, and has a handle', () => {
    mount();
    const panel = screen.getByRole('dialog', { name: 'Altro' });
    expect(panel.className).toContain('max-h-[85dvh]');
    expect(panel.className).toContain('bottom-0');
    expect(panel.className).not.toContain('h-[100dvh]');
    expect(handle()).toBeTruthy();
  });

  it('closes on a drag of its handle past 35% of its height', () => {
    const onClose = mount();
    drag(handle(), 100 + HEIGHT * 0.36, 2000);
    expect(onClose.mock.calls).toEqual([['swipe']]);
  });

  it('closes on a quick flick, faster than 0.3 px/ms', () => {
    const onClose = mount();
    drag(handle(), 160, 50);
    expect(onClose.mock.calls).toEqual([['swipe']]);
  });

  it('stays on a short, slow drag', () => {
    const onClose = mount();
    drag(handle(), 100 + HEIGHT * 0.3, 2000);
    expect(onClose).not.toHaveBeenCalled();
  });

  it('stays on an upward or a sideways drag', () => {
    const onClose = mount();
    drag(handle(), 0, 10);
    drag(handle(), 130, 10, 200);
    expect(onClose).not.toHaveBeenCalled();
  });

  it('closes on a drag inside its content while that content is at its top', () => {
    const onClose = mount();
    drag(screen.getByRole('button', { name: 'row' }), 400, 100);
    expect(onClose.mock.calls).toEqual([['swipe']]);
  });

  it('leaves a drag to scrolled content', () => {
    const onClose = mount();
    content().scrollTop = 40;
    drag(screen.getByRole('button', { name: 'row' }), 400, 100);
    expect(onClose).not.toHaveBeenCalled();
    drag(handle(), 400, 100);
    expect(onClose.mock.calls).toEqual([['swipe']]);
  });

  it('leaves a drag that starts in a field alone', () => {
    const onClose = mount();
    drag(screen.getByRole('textbox'), 400, 100);
    expect(onClose).not.toHaveBeenCalled();
  });

  it('follows the first finger only', () => {
    const onClose = mount();
    const finger = (identifier: number, clientY: number) => ({
      identifier,
      clientX: 100,
      clientY,
    });
    fireEvent.touchStart(handle(), { touches: [finger(1, 100)] });
    fireEvent.touchMove(handle(), { touches: [finger(1, 115)] });
    fireEvent.touchStart(handle(), { touches: [finger(1, 115), finger(2, 0)] });
    fireEvent.touchMove(handle(), { touches: [finger(1, 120), finger(2, 300)] });
    vi.advanceTimersByTime(2000);
    fireEvent.touchMove(handle(), { touches: [finger(1, 125), finger(2, 390)] });
    fireEvent.touchEnd(handle(), {
      touches: [finger(1, 125)],
      changedTouches: [finger(2, 390)],
    });
    expect(onClose).not.toHaveBeenCalled();
    fireEvent.touchMove(handle(), { touches: [finger(1, 300)] });
    fireEvent.touchEnd(handle(), { touches: [], changedTouches: [finger(1, 300)] });
    expect(onClose.mock.calls).toEqual([['swipe']]);
  });

  it('closes on Back, Escape and the backdrop as an explicit dismiss', () => {
    const onClose = mount();
    act(() => {
      closeRequest();
    });
    fireEvent.keyDown(document, { key: 'Escape' });
    fireEvent.click(screen.getAllByRole('button', { name: 'Close panel' })[0] as Element);
    expect(onClose.mock.calls).toEqual([['explicit'], ['explicit'], ['explicit']]);
  });

  it('returns focus to what opened it', () => {
    function Opener() {
      const [open, setOpen] = useState(false);
      return (
        <>
          <button
            type="button"
            onClick={() => {
              setOpen(true);
            }}
          >
            opener
          </button>
          <Drawer
            open={open}
            side="bottom"
            title="Altro"
            onClose={() => {
              setOpen(false);
            }}
          >
            <button type="button">row</button>
          </Drawer>
        </>
      );
    }
    render(<Opener />);
    const opener = screen.getByRole('button', { name: 'opener' });
    opener.focus();
    fireEvent.click(opener);
    expect(document.activeElement).not.toBe(opener);
    drag(handle(), 400, 100);
    expect(screen.queryByRole('dialog')).toBeNull();
    expect(document.activeElement).toBe(opener);
    expect(liveWatchers()).toHaveLength(0);
  });
});

// A tenant with its own header leaves the sheet nothing to focus until its chunk lands.
it('takes the focus into content that mounts after it opened', async () => {
  let land: () => void = () => undefined;
  const Late = lazy(
    () =>
      new Promise<{ default: () => React.JSX.Element }>((resolve) => {
        land = () => {
          resolve({ default: () => <button type="button">late</button> });
        };
      }),
  );
  function Opener() {
    const [open, setOpen] = useState(false);
    return (
      <>
        <button
          type="button"
          onClick={() => {
            setOpen(true);
          }}
        >
          open
        </button>
        <Drawer
          open={open}
          side="bottom"
          title="List"
          hideHeader
          onClose={() => {
            setOpen(false);
          }}
        >
          <Suspense fallback={null}>
            <Late />
          </Suspense>
        </Drawer>
      </>
    );
  }
  render(<Opener />);
  const opener = screen.getByRole('button', { name: 'open' });
  opener.focus();
  fireEvent.click(opener);

  await act(async () => {
    land();
    await Promise.resolve();
  });
  await waitFor(() => {
    expect(document.activeElement).toBe(screen.getByRole('button', { name: 'late' }));
  });

  fireEvent.keyDown(document.activeElement ?? document.body, { key: 'Escape' });
  expect(document.activeElement).toBe(opener);
});

describe('Drawer — a sheet and the keyboard', () => {
  /** A visible part of the page a test shrinks, as a keyboard drawn over the page does. */
  function stubVisualViewport() {
    const viewport = Object.assign(new EventTarget(), {
      height: window.innerHeight,
      offsetTop: 0,
      scale: 1,
    });
    vi.stubGlobal('visualViewport', viewport);
    return (next: { height: number; offsetTop?: number; scale?: number }) => {
      Object.assign(viewport, { offsetTop: 0, scale: 1 }, next);
      act(() => {
        viewport.dispatchEvent(new Event('resize'));
      });
    };
  }
  const layer = () => screen.getByRole('dialog', { name: 'Altro' }).parentElement?.style;

  it('stays in the part of the screen the keyboard leaves, and comes back', () => {
    const show = stubVisualViewport();
    mount();
    expect(layer()?.height).toBe('');
    show({ height: 420, offsetTop: 96 });
    expect([layer()?.top, layer()?.height, layer()?.bottom]).toEqual(['96px', '420px', 'auto']);
    expect(screen.getByRole('dialog', { name: 'Altro' }).className).toContain('max-h-full');
    show({ height: window.innerHeight });
    expect(layer()?.height).toBe('');
  });

  it('does not move for the browser’s own bar, or a page zoomed with two fingers', () => {
    const show = stubVisualViewport();
    mount();
    show({ height: window.innerHeight - 56 });
    expect(layer()?.height).toBe('');
    show({ height: window.innerHeight / 2, scale: 2 });
    expect(layer()?.height).toBe('');
  });
});
