import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { act, fireEvent, render, screen } from '@testing-library/react';
import '../../i18n/i18n';
import { closeRequest, stubCloseWatcher } from '../../shell/__tests__/closeWatcherStub';
import { RestartAuraControl } from '../RestartAuraControl';

let timeOut: () => void = () => undefined;
let stayedCallback: (() => void) | undefined;

vi.mock('../restartAura', () => ({
  browserRestartDeps: {},
  requestRestart: () => Promise.resolve('accepted'),
  watchRestart: (_deps: unknown, onTimeout: () => void, onStayed?: () => void) => {
    timeOut = onTimeout;
    stayedCallback = onStayed;
    return () => undefined;
  },
}));

beforeEach(() => {
  stubCloseWatcher();
});

afterEach(() => {
  vi.unstubAllGlobals();
});

describe('RestartAuraControl — a page that is kept', () => {
  // The first run has nothing unsaved that could keep the page: it restarts as it did.
  it.each([
    ['a page that asks to be told', () => undefined, true],
    ['the first run', undefined, false],
  ])('watches for it for %s', async (_name, onStayed, watched) => {
    stayedCallback = undefined;
    render(<RestartAuraControl ask={false} onStayed={onStayed} />);
    fireEvent.click(screen.getByRole('button', { name: 'Restart Aura' }));
    await screen.findByRole('alertdialog');
    expect(stayedCallback !== undefined).toBe(watched);
  });
});

describe('RestartAuraControl — Back', () => {
  it('is refused while Aura restarts, as Escape is, and closes once it has timed out', async () => {
    render(<RestartAuraControl />);
    fireEvent.click(screen.getByRole('button', { name: 'Restart Aura' }));
    fireEvent.click(screen.getByRole('button', { name: 'Restart' }));
    await screen.findByRole('alertdialog');
    act(() => {
      closeRequest();
    });
    expect(screen.getByRole('alertdialog')).toBeTruthy();

    act(() => {
      timeOut();
    });
    act(() => {
      closeRequest();
    });
    expect(screen.queryByRole('alertdialog')).toBeNull();
  });
});
