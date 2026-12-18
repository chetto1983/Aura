import { useEffect, useRef } from 'react';
import { act, fireEvent, render, screen, within } from '@testing-library/react';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import i18n from '../../../i18n/i18n';
import { PinList } from './PinList';
import { PIN_CAPS } from './pinProtocol';
import { usePins } from './usePins';

// The list as the panel uses it: fed by usePins from picks the frame posts.
function Harness({ onSend = vi.fn() }: { onSend?: () => void }) {
  const frame = useRef<HTMLIFrameElement>(null);
  const { pins, setCommenting, setNote, remove } = usePins(frame);
  useEffect(() => {
    setCommenting(true);
  }, [setCommenting]);
  return (
    <>
      <iframe ref={frame} title="artifact frame" />
      <PinList pins={pins} onNote={setNote} onRemove={remove} onSend={onSend} />
    </>
  );
}

const rect = { x: 0, y: 0, width: 120.4, height: 39.6 };

function pickFromFrame(fields: Record<string, unknown>) {
  const source = screen.getByTitle<HTMLIFrameElement>('artifact frame').contentWindow;
  act(() => {
    window.dispatchEvent(
      new MessageEvent('message', {
        data: { source: 'aura-annotate', type: 'pick', kind: 'element', rect, ...fields },
        source,
      }),
    );
  });
}

const items = () => screen.getAllByRole('listitem');

describe('PinList', () => {
  beforeEach(async () => {
    await i18n.changeLanguage('en');
  });

  it('shows each pin with its number and a note field', () => {
    render(<Harness />);
    pickFromFrame({ selector: '#kpi', tag: 'h2', text: 'Ordini' });
    pickFromFrame({ selector: 'main>div.card', tag: 'div', text: 'Fatturato 12k' });
    pickFromFrame({ selector: 'main>svg', tag: 'svg' });
    pickFromFrame({ kind: 'area' });

    // The same target line the packed text carries for the agent.
    expect(items().map((item) => item.textContent)).toEqual([
      '1<h2> "Ordini"',
      '2<div> "Fatturato 12k"',
      '3<svg>',
      '4Area 120×40',
    ]);
    for (const n of [1, 2, 3, 4]) {
      expect(screen.getByRole('textbox', { name: `Note for pin ${String(n)}` })).toBeTruthy();
    }
    expect(
      screen.getByRole<HTMLButtonElement>('button', { name: 'Send to the agent (4)' }).disabled,
    ).toBe(false);
  });

  it('shows the tag before the text of a table cell, like a heading', () => {
    render(<Harness />);
    pickFromFrame({ selector: 'tr>td', tag: 'td', text: '1.240' });
    expect(items()[0]?.textContent).toBe('1<td> "1.240"');
  });

  it('names a pick with neither tag nor text by its selector', () => {
    render(<Harness />);
    pickFromFrame({ selector: 'main>svg' });
    expect(items()[0]?.textContent).toBe('1main>svg');
  });

  it('offers no send button when there is nowhere to send', () => {
    render(<PinList pins={[]} onNote={vi.fn()} onRemove={vi.fn()} />);
    expect(screen.queryByRole('button', { name: /^Send to the agent/ })).toBeNull();
  });

  it('caps its height and scrolls, so the frame keeps the rest', () => {
    render(<Harness />);
    for (let i = 0; i < 5; i++) pickFromFrame({ tag: 'p', text: `p${String(i)}` });
    const box = screen.getByRole('list').parentElement;
    expect(box?.className).toContain('max-h-[40%]');
    expect(box?.className).toContain('overflow-y-auto');
  });

  it('calls onSend, and offers nothing to send with no pins', () => {
    const onSend = vi.fn();
    const { unmount } = render(<Harness onSend={onSend} />);
    pickFromFrame({ tag: 'p', text: 'one' });
    fireEvent.click(screen.getByRole('button', { name: 'Send to the agent (1)' }));
    expect(onSend).toHaveBeenCalledOnce();
    unmount();

    render(<PinList pins={[]} onNote={vi.fn()} onRemove={vi.fn()} onSend={onSend} />);
    expect(
      screen.getByRole<HTMLButtonElement>('button', { name: 'Send to the agent (0)' }).disabled,
    ).toBe(true);
  });

  it('removing a pin keeps the other numbers', () => {
    render(<Harness />);
    for (const text of ['one', 'two', 'three']) pickFromFrame({ tag: 'p', text });
    fireEvent.change(screen.getByRole('textbox', { name: 'Note for pin 3' }), {
      target: { value: 'più grande' },
    });

    fireEvent.click(screen.getByRole('button', { name: 'Remove pin 2' }));
    expect(
      items().map((item) => within(item).getByRole('textbox').getAttribute('aria-label')),
    ).toEqual(['Note for pin 1', 'Note for pin 3']);
    expect(screen.getByRole<HTMLTextAreaElement>('textbox', { name: 'Note for pin 3' }).value).toBe(
      'più grande',
    );

    pickFromFrame({ tag: 'p', text: 'four' });
    expect(screen.getByRole('textbox', { name: 'Note for pin 4' })).toBeTruthy();
  });

  it('caps the note at 2000 chars', () => {
    render(<Harness />);
    pickFromFrame({ tag: 'p', text: 'one' });
    const note = screen.getByRole<HTMLTextAreaElement>('textbox', { name: 'Note for pin 1' });
    expect(note.maxLength).toBe(PIN_CAPS.note);
    fireEvent.change(note, { target: { value: 'x'.repeat(2500) } });
    expect(note.value).toHaveLength(2000);
  });

  it('speaks Italian', async () => {
    await i18n.changeLanguage('it');
    render(<Harness />);
    pickFromFrame({ kind: 'area' });
    expect(screen.getByRole('textbox', { name: 'Nota per il pin 1' })).toBeTruthy();
    expect(screen.getByRole('button', { name: 'Rimuovi pin 1' })).toBeTruthy();
    expect(screen.getByRole('button', { name: "Invia all'agente (1)" })).toBeTruthy();
  });
});
