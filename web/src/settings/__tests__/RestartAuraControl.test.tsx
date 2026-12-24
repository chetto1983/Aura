import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { act, fireEvent, render, screen } from '@testing-library/react';
import '../../i18n/i18n';
import { closeRequest, stubCloseWatcher } from '../../shell/__tests__/closeWatcherStub';
import { RestartAuraControl } from '../RestartAuraControl';

let timeOut: () => void = () => undefined;

vi.mock('../restartAura', () => ({
  browserRestartDeps: {},
  requestRestart: () => Promise.resolve('accepted'),
  watchRestart: (_deps: unknown, onTimeout: () => void) => {
    timeOut = onTimeout;
    return () => undefined;
  },
}));

beforeEach(() => {
  stubCloseWatcher();
});

afterEach(() => {
  vi.unstubAllGlobals();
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
