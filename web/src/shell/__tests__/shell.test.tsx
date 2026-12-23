import { afterEach, describe, expect, it, vi } from 'vitest';
import { fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { useState } from 'react';
import { MemoryRouter } from 'react-router';
import '../../i18n/i18n';
import { Drawer } from '../Drawer';
import { ModeSwitcher } from '../ModeSwitcher';
import { MobileAppSidebar } from '../MobileAppSidebar';
import { useEdgeSwipe } from '../useEdgeSwipe';
import { useRoutedSurface } from '../useRoutedSurface';
import { MODES, type SurfaceIntent } from '../modes';
import { ConfirmDialog } from '@/components/ui/confirm-dialog';
import { Button } from '@/components/ui/button';

function EdgeProbe({
  onLeft,
  onRight,
}: {
  readonly onLeft: () => void;
  readonly onRight: () => void;
}) {
  const handlers = useEdgeSwipe({ onLeftEdge: onLeft, onRightEdge: onRight });
  return (
    <div data-testid="edge-probe" {...handlers}>
      edge
    </div>
  );
}

function SurfaceProbe() {
  const { surface, setSurface } = useRoutedSurface();
  return (
    <>
      <p>{surface}</p>
      <button
        type="button"
        onClick={() => {
          setSurface('graph');
        }}
      >
        graph
      </button>
      <button
        type="button"
        onClick={() => {
          setSurface('documents');
        }}
      >
        documents
      </button>
    </>
  );
}

describe('shell utilities', () => {
  afterEach(() => {
    localStorage.clear();
    document.body.style.overflow = '';
    vi.restoreAllMocks();
  });

  it('closes only the nested confirmation on Escape and leaves the drawer usable', async () => {
    function Example() {
      const [drawer, setDrawer] = useState(true);
      const [confirm, setConfirm] = useState(false);
      return (
        <Drawer
          open={drawer}
          title="Navigation"
          side="left"
          onClose={() => {
            setDrawer(false);
          }}
        >
          <ConfirmDialog
            open={confirm}
            onOpenChange={setConfirm}
            trigger={<Button>Delete saved view</Button>}
            title="Delete this saved view?"
            cancelLabel="Cancel"
            confirmLabel="Confirm"
            onConfirm={() => undefined}
          />
        </Drawer>
      );
    }
    render(<Example />);
    const trigger = screen.getByRole('button', { name: 'Delete saved view' });
    trigger.focus();
    fireEvent.click(trigger);
    fireEvent.keyDown(screen.getByRole('button', { name: 'Cancel' }), { key: 'Escape' });
    await waitFor(() => {
      expect(screen.queryByRole('dialog', { name: 'Delete this saved view?' })).toBeNull();
      expect(screen.getByRole('dialog', { name: 'Navigation' })).toBeTruthy();
      expect(document.activeElement).toBe(trigger);
    });
    fireEvent.keyDown(trigger, { key: 'Escape' });
    await waitFor(() => {
      expect(screen.queryByRole('dialog', { name: 'Navigation' })).toBeNull();
    });
  });

  it('Drawer traps focus, closes on Escape, and restores scroll lock on unmount', () => {
    const onClose = vi.fn();
    const { unmount } = render(
      <Drawer open title="Navigation" side="left" onClose={onClose}>
        <button type="button">First</button>
        <button type="button">Last</button>
      </Drawer>,
    );

    const dialog = screen.getByRole('dialog', { name: 'Navigation' });
    const closeButton = within(dialog).getByRole('button', { name: 'Close panel' });
    expect(dialog).toBeTruthy();
    expect(closeButton.getAttribute('data-slot')).toBe('button');
    expect(document.body.style.overflow).toBe('hidden');
    expect(document.activeElement).toBe(closeButton);

    screen.getByRole('button', { name: 'Last' }).focus();
    fireEvent.keyDown(document, { key: 'Tab' });
    expect(document.activeElement).toBe(closeButton);

    fireEvent.keyDown(document, { key: 'Escape' });
    expect(onClose).toHaveBeenCalled();

    unmount();
    expect(document.body.style.overflow).toBe('');
  });

  it('Drawer passes the explicit intent on close button, Escape, and backdrop tap (§3.1c)', () => {
    const onClose = vi.fn();
    render(
      <Drawer open title="Navigation" side="left" onClose={onClose}>
        <button type="button">First</button>
      </Drawer>,
    );
    const dialog = screen.getByRole('dialog', { name: 'Navigation' });

    fireEvent.click(within(dialog).getByRole('button', { name: 'Close panel' }));
    fireEvent.keyDown(document, { key: 'Escape' });
    // Two buttons share the label; the first is the full-bleed backdrop scrim.
    const [scrim] = screen.getAllByRole('button', { name: 'Close panel' });
    if (!scrim) throw new Error('expected a backdrop scrim button');
    fireEvent.click(scrim);

    expect(onClose).toHaveBeenCalledTimes(3);
    for (const call of onClose.mock.calls) {
      expect(call[0]).toBe('explicit');
    }
  });

  it('Drawer restores focus to its opener after an explicit close', () => {
    const onClose = vi.fn();
    const closed = (
      <>
        <button type="button">Open artifacts</button>
        <Drawer open={false} title="Artifacts" side="right" onClose={onClose}>
          <button type="button">Artifact action</button>
        </Drawer>
      </>
    );
    const { rerender } = render(closed);
    const opener = screen.getByRole('button', { name: 'Open artifacts' });
    opener.focus();
    rerender(
      <>
        <button type="button">Open artifacts</button>
        <Drawer open title="Artifacts" side="right" onClose={onClose}>
          <button type="button">Artifact action</button>
        </Drawer>
      </>,
    );
    expect(document.activeElement).not.toBe(opener);

    rerender(closed);
    expect(document.activeElement).toBe(opener);
  });

  it('Drawer renders nothing when closed', () => {
    render(
      <Drawer open={false} title="Navigation" side="right" onClose={() => undefined}>
        <button type="button">Hidden</button>
      </Drawer>,
    );
    expect(screen.queryByRole('dialog')).toBeNull();
  });

  it('useEdgeSwipe wires the ref to the rendered element and opens drawers from edge swipes', () => {
    // Full §3.1b gesture matrix lives in useEdgeSwipe.test.ts; this asserts the
    // {...handlers}→ref spread reaches a React-rendered host and the gesture fires.
    const onLeft = vi.fn();
    const onRight = vi.fn();
    Object.defineProperty(window, 'innerWidth', { configurable: true, value: 400 });
    render(<EdgeProbe onLeft={onLeft} onRight={onRight} />);
    const probe = screen.getByTestId('edge-probe');

    function touch(type: string, x: number, y: number): void {
      const event = new Event(type, { bubbles: true, cancelable: true });
      const list = [{ clientX: x, clientY: y, target: probe }];
      Object.defineProperty(event, 'touches', { value: list, configurable: true });
      Object.defineProperty(event, 'changedTouches', { value: list, configurable: true });
      Object.defineProperty(event, 'target', { value: probe, configurable: true });
      probe.dispatchEvent(event);
    }

    touch('touchstart', 4, 100);
    touch('touchmove', 220, 104); // >10px, horizontal, past 50%
    touch('touchend', 220, 104);
    expect(onLeft).toHaveBeenCalledTimes(1);

    touch('touchstart', 396, 100);
    touch('touchmove', 150, 104); // right edge, right→left, past 50%
    touch('touchend', 150, 104);
    expect(onRight).toHaveBeenCalledTimes(1);
  });

  it('useRoutedSurface falls back to chat for a surface that no longer exists', () => {
    // 'displays' was a nav entry once; a browser that stored it must land on chat rather
    // than on a surface with nothing behind it.
    localStorage.setItem('aura.shell.surface', 'displays');
    render(
      <MemoryRouter>
        <SurfaceProbe />
      </MemoryRouter>,
    );
    expect(screen.getByText('chat')).toBeTruthy();
  });

  it('useRoutedSurface switches to + persists the live graph surface (Phase 27)', () => {
    render(
      <MemoryRouter>
        <SurfaceProbe />
      </MemoryRouter>,
    );
    expect(screen.getByText('chat')).toBeTruthy();
    fireEvent.click(screen.getByRole('button', { name: 'graph' }));
    // The surface <p> now reads 'graph' (the button shares the text, so query the paragraph).
    expect(screen.getByText('graph', { selector: 'p' })).toBeTruthy();
    expect(localStorage.getItem('aura.shell.surface')).toBe('graph');
  });

  it('the header and the drawer list the same real surfaces, none of them disabled', () => {
    const selected: SurfaceIntent[] = [];
    const select = (mode: SurfaceIntent) => {
      selected.push(mode);
    };
    render(
      <>
        <ModeSwitcher active="chat" onSelect={select} />
        <MobileAppSidebar activeMode="chat" onModeSelect={select}>
          {null}
        </MobileAppSidebar>
      </>,
    );

    const header = screen.getByRole('navigation', { name: 'Primary' });
    const primary = within(header);
    const mobile = within(screen.getByRole('navigation', { name: 'Modes' }));
    expect(header.className).toContain('overflow-x-auto');
    expect(header.className).toContain('shell-mode-switcher');
    expect(primary.getByRole('button', { name: 'Governance' }).className).toContain('shrink-0');

    const names = (nav: typeof primary) => nav.getAllByRole('button').map((b) => b.textContent);
    expect(names(mobile)).toEqual(names(primary));
    expect(names(primary)).toHaveLength(MODES.length);
    for (const nav of [primary, mobile]) {
      const chat = nav.getByRole('button', { name: 'Chat' });
      expect(chat.getAttribute('data-slot')).toBe('button');
      expect(chat.getAttribute('aria-current')).toBe('page');
      for (const button of nav.getAllByRole('button')) {
        expect(button.getAttribute('aria-disabled')).toBeNull();
      }
      // The retired placeholders: a disabled tab is a promise the product never kept.
      for (const gone of ['Tree', 'Displays']) {
        expect(nav.queryByRole('button', { name: gone })).toBeNull();
      }
    }
    fireEvent.click(primary.getByRole('button', { name: 'Graph' }));
    fireEvent.click(mobile.getByRole('button', { name: 'Settings' }));
    expect(selected).toEqual(['graph', 'settings']);
  });
});
