import { useRef } from 'react';
import { act, fireEvent, render, screen } from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { LEAD_CARD_ATTRIBUTE, showTop, THREAD_ATTRIBUTE, useHeldCard } from '../useHeldCard';

// jsdom has no layout, so the thread's is written here: a view 100 high over the content, with
// the card at `cardTop`. A resize is what the browser's ResizeObserver would report.
const layout = { cardTop: 0, cardHeight: 0, height: 0, view: 100 };
const observers = new Set<() => void>();

function resize(next: Partial<typeof layout>) {
  Object.assign(layout, next);
  act(() => {
    for (const notify of [...observers]) notify();
  });
}

interface ThreadProps {
  readonly leadCard?: string;
  readonly ready?: boolean;
  readonly viewportKey?: number;
  readonly messages?: readonly string[];
}

function Thread({ leadCard, ready = true, viewportKey = 0, messages = [] }: ThreadProps) {
  const viewportRef = useRef<HTMLDivElement>(null);
  useHeldCard({ viewportRef, viewportKey, leadCard, ready });
  return (
    <div key={viewportKey} ref={viewportRef} data-testid="viewport" {...{ [THREAD_ATTRIBUTE]: '' }}>
      {messages.map((id) => (
        <p key={id}>{id}</p>
      ))}
      {leadCard !== undefined ? <div {...{ [LEAD_CARD_ATTRIBUTE]: '' }}>{leadCard}</div> : null}
    </div>
  );
}

function viewport(): HTMLElement {
  return screen.getByTestId('viewport');
}

function scrollTo(top: number) {
  viewport().scrollTop = top;
  fireEvent.scroll(viewport());
}

beforeEach(() => {
  Object.assign(layout, { cardTop: 380, cardHeight: 80, height: 460, view: 100 });
  vi.stubGlobal(
    'ResizeObserver',
    class {
      private readonly notify: () => void;
      constructor(callback: () => void) {
        this.notify = callback;
      }
      observe() {
        observers.add(this.notify);
      }
      disconnect() {
        observers.delete(this.notify);
      }
    },
  );
  vi.spyOn(Element.prototype, 'scrollHeight', 'get').mockImplementation(() => layout.height);
  vi.spyOn(HTMLElement.prototype, 'clientHeight', 'get').mockImplementation(() => layout.view);
  vi.spyOn(Element.prototype, 'getBoundingClientRect').mockImplementation(function (this: Element) {
    const card = this.hasAttribute(LEAD_CARD_ATTRIBUTE);
    const top = card ? layout.cardTop - viewport().scrollTop : 0;
    return { top, bottom: top + (card ? layout.cardHeight : layout.view) } as DOMRect;
  });
});

afterEach(() => {
  vi.unstubAllGlobals();
  vi.restoreAllMocks();
  observers.clear();
});

describe('useHeldCard', () => {
  it('scrolls the thread alone, the least that shows a short card whole', () => {
    const scrollIntoView = vi.spyOn(Element.prototype, 'scrollIntoView');
    render(<Thread leadCard="one" />);
    expect(viewport().scrollTop).toBe(360);
    expect(scrollIntoView).not.toHaveBeenCalled();
  });

  it('lands a card taller than the thread with its top at the thread top', () => {
    layout.cardHeight = 600;
    render(<Thread leadCard="one" />);
    expect(viewport().scrollTop).toBe(380);
  });

  it('leaves a card already in view where it is', () => {
    layout.cardTop = 10;
    render(<Thread leadCard="one" />);
    expect(viewport().scrollTop).toBe(0);
  });

  it("cancels assistant-ui's own jump to the bottom once per card", () => {
    const wheel = vi.fn();
    const { rerender } = render(<Thread />);
    viewport().addEventListener('wheel', wheel);
    rerender(<Thread leadCard="one" />);
    rerender(<Thread leadCard="one" />);
    expect(wheel).toHaveBeenCalledTimes(1);
  });

  // The history loads a commit before its messages reach the DOM: the card is placed over an
  // empty thread, and thousands of pixels are then drawn above it.
  it('keeps the card in place when the history is drawn above it', () => {
    layout.cardTop = 0;
    layout.cardHeight = 600;
    render(<Thread leadCard="one" />);
    expect(viewport().scrollTop).toBe(0);
    resize({ cardTop: 8_000, height: 8_600 });
    expect(viewport().scrollTop).toBe(8_000);
    resize({ cardTop: 7_780, height: 8_380 });
    expect(viewport().scrollTop).toBe(7_780);
  });

  it('watches the messages drawn after the card was placed', async () => {
    const observe = vi.spyOn(ResizeObserver.prototype, 'observe');
    const { rerender } = render(<Thread leadCard="one" />);
    observe.mockClear();
    rerender(<Thread leadCard="one" messages={['late']} />);
    await vi.waitFor(() => {
      expect(observe).toHaveBeenCalledWith(screen.getByText('late'));
    });
  });

  it('waits for the thread to be ready', () => {
    const { rerender } = render(<Thread leadCard="one" ready={false} />);
    resize({ height: 500 });
    expect(viewport().scrollTop).toBe(0);
    rerender(<Thread leadCard="one" />);
    expect(viewport().scrollTop).toBe(360);
  });

  it.each([
    ['wheel', () => fireEvent.wheel(viewport())],
    ['pointer', () => fireEvent.pointerDown(viewport())],
    ['key', () => fireEvent.keyDown(viewport(), { key: 'PageUp' })],
    [
      'scroll with no input, as a screen reader does',
      () => {
        scrollTo(50);
      },
    ],
  ])('never pulls the reader back after their first %s', (_, move) => {
    render(<Thread leadCard="one" />);
    move();
    scrollTo(50);
    resize({ cardTop: 900, height: 980 });
    expect(viewport().scrollTop).toBe(50);
  });

  it("does not take the browser's clamp after a shrink for the reader", () => {
    render(<Thread leadCard="one" />);
    Object.assign(layout, { cardTop: 200, height: 280 });
    scrollTo(180);
    resize({ cardTop: 300, height: 380 });
    expect(viewport().scrollTop).toBe(280);
  });

  // The run is parked and the composer locked: the reader must see why.
  it('brings a card that arrives to a reader who is up the thread, once', () => {
    const { rerender } = render(<Thread />);
    fireEvent.wheel(viewport());
    scrollTo(50);
    rerender(<Thread leadCard="one" />);
    expect(viewport().scrollTop).toBe(360);

    fireEvent.wheel(viewport());
    scrollTo(50);
    rerender(<Thread leadCard="one" messages={['late']} />);
    resize({ cardTop: 900, height: 980 });
    expect(viewport().scrollTop).toBe(50);
  });

  it('shows the next card once the first is answered, wherever its buttons left the reader', () => {
    const { rerender } = render(<Thread leadCard="one" />);
    fireEvent.pointerDown(viewport());
    scrollTo(100);
    rerender(<Thread leadCard="two" />);
    expect(viewport().scrollTop).toBe(360);
  });

  it('holds nothing once the card is answered', () => {
    const { rerender } = render(<Thread leadCard="one" />);
    rerender(<Thread />);
    viewport().scrollTop = 0;
    resize({ height: 900 });
    expect(viewport().scrollTop).toBe(0);
  });

  it('places the card in the viewport on screen when it is mounted afresh', () => {
    const { rerender } = render(<Thread leadCard="one" />);
    const before = viewport();
    rerender(<Thread leadCard="one" viewportKey={1} />);
    expect(viewport()).not.toBe(before);
    expect(viewport().scrollTop).toBe(360);
  });
});

describe('showTop', () => {
  it.each([
    ['above the thread', 500, 380],
    ['in sight, though its end is not', 330, 330],
    ['below the thread', 100, 100],
  ])('moves the thread only for a top out of sight above it: %s', (_, from, to) => {
    render(<Thread leadCard="one" ready={false} />);
    viewport().scrollTop = from;
    showTop(screen.getByText('one'));
    expect(viewport().scrollTop).toBe(to);
  });
});
