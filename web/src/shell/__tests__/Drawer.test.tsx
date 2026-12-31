import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { act, fireEvent, render, screen } from '@testing-library/react';
import { useState } from 'react';
import '../../i18n/i18n';
import { ConfirmDialog } from '../../components/ui/confirm-dialog';
import { Drawer, type DrawerCloseIntent } from '../Drawer';
import { closeRequest, liveWatchers, stubCloseWatcher } from './closeWatcherStub';

beforeEach(() => {
  Object.defineProperty(window, 'innerWidth', { configurable: true, value: 400 });
  stubCloseWatcher();
});

afterEach(() => {
  vi.unstubAllGlobals();
});

function mount(side: 'left' | 'right') {
  const onClose = vi.fn<(intent?: DrawerCloseIntent) => void>();
  render(
    <Drawer open side={side} title="Aura" onClose={onClose}>
      <button type="button">row</button>
      <input aria-label="search" />
    </Drawer>,
  );
  return onClose;
}

type Point = readonly [number, number];

function drag(target: Element, from: Point, to: Point) {
  const at = ([clientX, clientY]: Point) => [{ clientX, clientY }];
  const middle: Point = [(from[0] + to[0]) / 2, (from[1] + to[1]) / 2];
  fireEvent.touchStart(target, { touches: at(from) });
  fireEvent.touchMove(target, { touches: at(middle) });
  fireEvent.touchMove(target, { touches: at(to) });
  fireEvent.touchEnd(target, { touches: [], changedTouches: at(to) });
}

describe('Drawer — the finger closes it', () => {
  it.each([
    ['left', 300, 60],
    ['right', 60, 300],
  ] as const)('a swipe back to the %s edge closes it as a swipe', (side, start, end) => {
    const onClose = mount(side);
    drag(screen.getByRole('button', { name: 'row' }), [start, 100], [end, 104]);
    expect(onClose.mock.calls).toEqual([['swipe']]);
  });

  it('a swipe that starts on the panel itself closes it', () => {
    const onClose = mount('left');
    drag(screen.getByRole('dialog'), [300, 100], [60, 104]);
    expect(onClose.mock.calls).toEqual([['swipe']]);
  });

  it('a swipe away from the edge of its side does not close it', () => {
    const onClose = mount('left');
    drag(screen.getByRole('button', { name: 'row' }), [60, 100], [300, 104]);
    expect(onClose).not.toHaveBeenCalled();
  });

  it('a vertical drag does not close it', () => {
    const onClose = mount('left');
    drag(screen.getByRole('button', { name: 'row' }), [300, 100], [280, 400]);
    expect(onClose).not.toHaveBeenCalled();
  });

  it('a drag that starts in a text input does not close it', () => {
    const onClose = mount('left');
    drag(screen.getByRole('textbox'), [300, 100], [60, 104]);
    expect(onClose).not.toHaveBeenCalled();
  });

  it('a drag that starts in a data-no-swipe area does not close it', () => {
    const onClose = vi.fn();
    render(
      <Drawer open side="left" title="Aura" onClose={onClose}>
        <div data-no-swipe>
          <button type="button">chip</button>
        </div>
      </Drawer>,
    );
    drag(screen.getByRole('button', { name: 'chip' }), [300, 100], [60, 104]);
    expect(onClose).not.toHaveBeenCalled();
  });

  it('swipes again after it was closed and reopened', () => {
    const onClose = vi.fn();
    const tree = (open: boolean) => (
      <Drawer open={open} side="left" title="Aura" onClose={onClose}>
        <p>list</p>
      </Drawer>
    );
    const view = render(tree(true));
    view.rerender(tree(false));
    view.rerender(tree(true));
    drag(screen.getByText('list'), [300, 100], [60, 104]);
    expect(onClose).toHaveBeenCalledTimes(1);
  });
});

describe('Drawer — Back and Escape close it', () => {
  it('a close request closes it as an explicit dismiss', () => {
    const onClose = mount('left');
    act(() => {
      closeRequest();
    });
    expect(onClose.mock.calls).toEqual([['explicit']]);
  });

  it('Escape closes once', () => {
    const onClose = mount('left');
    fireEvent.keyDown(screen.getByRole('button', { name: 'row' }), { key: 'Escape' });
    expect(onClose.mock.calls).toEqual([['explicit']]);
  });

  it('closed by its X, it leaves no watcher to eat the next Back', () => {
    function Tenant() {
      const [open, setOpen] = useState(true);
      return (
        <Drawer
          open={open}
          side="left"
          title="Aura"
          onClose={() => {
            setOpen(false);
          }}
        >
          <p>list</p>
        </Drawer>
      );
    }
    render(<Tenant />);
    expect(liveWatchers()).toHaveLength(1);
    const [, header] = screen.getAllByRole('button', { name: 'Close panel' });
    if (header === undefined) throw new Error('no header close');
    fireEvent.click(header);
    expect(screen.queryByRole('dialog')).toBeNull();
    expect(liveWatchers()).toHaveLength(0);
  });
});

describe('a question over the drawer', () => {
  function Layers({ onDrawer }: { readonly onDrawer: () => void }) {
    const [asking, setAsking] = useState(false);
    return (
      <Drawer open side="left" title="Aura" onClose={onDrawer}>
        <button
          type="button"
          onClick={() => {
            setAsking(true);
          }}
        >
          remove
        </button>
        <ConfirmDialog
          open={asking}
          onOpenChange={setAsking}
          title="Delete?"
          cancelLabel="Keep"
          confirmLabel="Delete"
          onConfirm={vi.fn()}
        />
      </Drawer>
    );
  }

  it.each(['Back', 'Escape'])('one %s closes the question only', (how) => {
    const onDrawer = vi.fn();
    render(<Layers onDrawer={onDrawer} />);
    fireEvent.click(screen.getByRole('button', { name: 'remove' }));
    const question = screen.getByRole('dialog', { name: 'Delete?' });
    if (how === 'Back') {
      act(() => {
        closeRequest();
      });
    } else {
      fireEvent.keyDown(question, { key: 'Escape' });
    }
    expect(screen.queryByRole('dialog', { name: 'Delete?' })).toBeNull();
    expect(onDrawer).not.toHaveBeenCalled();
    expect(liveWatchers()).toHaveLength(1);
  });
});

describe('a drawer over a drawer', () => {
  it('takes Escape alone, and leaves it to the one under it once closed', () => {
    const under = vi.fn();
    const over = vi.fn();
    const two = (upper: boolean) => (
      <>
        <Drawer open side="right" title="Under" onClose={under}>
          <button type="button">row</button>
        </Drawer>
        <Drawer open={upper} side="bottom" title="Over" onClose={over}>
          <button type="button">verb</button>
        </Drawer>
      </>
    );
    const { rerender } = render(two(true));
    fireEvent.keyDown(document, { key: 'Escape' });
    expect(over).toHaveBeenCalledTimes(1);
    expect(under).not.toHaveBeenCalled();
    rerender(two(false));
    fireEvent.keyDown(document, { key: 'Escape' });
    expect(under).toHaveBeenCalledTimes(1);
  });
});

describe('Drawer — its edge', () => {
  it.each([
    ['left', 'border-r'],
    ['right', 'border-l'],
  ] as const)('has a line on the %s only while some of the page shows beside it', (side, line) => {
    const { rerender } = render(
      <Drawer open side={side} title="Aura" onClose={vi.fn()} children="x" />,
    );
    expect(screen.getByRole('dialog').className).toContain(line);
    rerender(<Drawer open wide side={side} title="Aura" onClose={vi.fn()} children="x" />);
    expect(screen.getByRole('dialog').className).not.toContain(line);
  });
});
