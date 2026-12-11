import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { act, render, screen } from '@testing-library/react';
import i18n from '../../i18n/i18n'; // side-effect: initialise i18next so t() resolves keys
import { WorkingLine } from '../WorkingLine';

// WorkingLine is the row above the composer while a run is live (brand-ponte spec, §The working
// line): the sweeping mark, the label in the live region, and seconds kept out of it.

beforeEach(() => {
  vi.useFakeTimers();
});

afterEach(() => {
  vi.useRealTimers();
  if (i18n.language !== 'en') void i18n.changeLanguage('en');
});

function seconds() {
  const node = screen.getByTestId('working-line-elapsed');
  return node.textContent;
}

describe('WorkingLine', () => {
  it('announces the label once and keeps the ticking seconds out of the live region', () => {
    render(<WorkingLine />);
    const status = screen.getByRole('status');
    expect(status.textContent).toContain('Working…');
    expect(screen.getByTestId('working-line-elapsed').getAttribute('aria-hidden')).toBe('true');
    expect(status.querySelector('svg')?.getAttribute('aria-hidden')).toBe('true');
    expect(status.querySelector('.aura-mark-sweep')).not.toBeNull();
    expect(status.querySelector('.aura-thinking-shimmer')?.textContent).toBe('Working…');
  });

  it('counts whole seconds since it appeared, then minutes', () => {
    render(<WorkingLine />);
    expect(seconds()).toBe('0 s');
    act(() => {
      vi.advanceTimersByTime(7_000);
    });
    expect(seconds()).toBe('7 s');
    act(() => {
      vi.advanceTimersByTime(58_000);
    });
    expect(seconds()).toBe('1 min 5 s');
  });

  it('speaks Italian in the Italian cockpit', async () => {
    await act(async () => {
      await i18n.changeLanguage('it');
    });
    render(<WorkingLine />);
    expect(screen.getByRole('status').textContent).toContain('Sto lavorando…');
  });

  it('stops its clock when it goes', () => {
    const { unmount } = render(<WorkingLine />);
    expect(vi.getTimerCount()).toBe(1);
    unmount();
    expect(vi.getTimerCount()).toBe(0);
  });
});
