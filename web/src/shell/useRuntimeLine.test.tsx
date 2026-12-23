import { useEffect, useState } from 'react';
import { fireEvent, render, screen } from '@testing-library/react';
import { describe, expect, it, vi } from 'vitest';
import type { SurfaceIntent } from './modes';
import { useRuntimeLine } from './useRuntimeLine';

const line = vi.hoisted(() => ({ mounts: 0 }));
// Stands for the line's own state: what it gathers while nobody looks.
vi.mock('../chat/RuntimeFooter', () => ({
  RuntimeFooter: function Line() {
    const [turns, setTurns] = useState(0);
    useEffect(() => {
      line.mounts += 1;
    }, []);
    return (
      <button
        onClick={() => {
          setTurns((n) => n + 1);
        }}
      >
        turns {turns}
      </button>
    );
  },
}));

interface ShellProps {
  readonly phone?: boolean;
  readonly conversationId?: string;
  readonly surface?: SurfaceIntent;
}

function Shell({ phone = true, conversationId = 'c1', surface = 'chat' }: ShellProps) {
  const runtime = useRuntimeLine(surface, phone, {
    conversationId,
    usageState: { runId: 0, phase: 'idle', usage: undefined },
    windowTokens: undefined,
  });
  const [open, setOpen] = useState(false);
  return (
    <>
      <div data-testid="dock">{runtime.dock}</div>
      {runtime.mounted}
      <button
        onClick={() => {
          setOpen((was) => !was);
        }}
      >
        panel
      </button>
      {open ? <section aria-label="panel">{runtime.phone?.footer}</section> : null}
    </>
  );
}

const toggle = () => {
  fireEvent.click(screen.getByRole('button', { name: 'panel' }));
};
const panel = () => screen.getByRole('region', { name: 'panel' });
const turns = () => screen.queryByRole('button', { name: /turns/ });

describe('useRuntimeLine', () => {
  it('shows a phone’s line only in the open panel, with what it gathered while closed', () => {
    line.mounts = 0;
    const { rerender } = render(<Shell />);
    expect(turns()).toBeNull();
    toggle();
    fireEvent.click(screen.getByRole('button', { name: 'turns 0' }));
    toggle();
    expect(turns()).toBeNull();
    // Another page keeps it mounted and out of the panel.
    rerender(<Shell surface="crm" />);
    toggle();
    expect(panel()).toHaveTextContent('');
    rerender(<Shell />);
    expect(panel()).toHaveTextContent('turns 1');
    expect(line.mounts).toBe(1);
  });

  it('has no line without a conversation', () => {
    render(<Shell conversationId="" />);
    toggle();
    expect(panel()).toHaveTextContent('');
    expect(turns()).toBeNull();
  });

  it('puts a desktop’s line at the bottom edge, on the chat only', () => {
    const { rerender } = render(<Shell phone={false} />);
    expect(screen.getByTestId('dock')).toHaveTextContent('turns 0');
    rerender(<Shell phone={false} surface="crm" />);
    expect(turns()).toBeNull();
  });
});
