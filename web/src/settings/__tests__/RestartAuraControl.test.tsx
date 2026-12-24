import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { act, fireEvent, render, screen } from '@testing-library/react';
import '../../i18n/i18n';
import { closeRequest, stubCloseWatcher } from '../../shell/__tests__/closeWatcherStub';
import { RestartAuraControl } from '../RestartAuraControl';

let timeOut: () => void = () => undefined;
let stayedCallback: { readonly unsaved: () => boolean } | undefined;

vi.mock('../restartAura', () => ({
  browserRestartDeps: {},
  requestRestart: () => Promise.resolve('accepted'),
  watchRestart: (_deps: unknown, onTimeout: () => void, stay?: { unsaved: () => boolean }) => {
    timeOut = onTimeout;
    stayedCallback = stay;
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

describe('RestartAuraControl — the overlay and its watch', () => {
  it.each([true, false])('says whether something is unsaved: %s', async (unsaved) => {
    render(<RestartAuraControl ask={false} unsaved={unsaved} onStayed={() => undefined} />);
    fireEvent.click(screen.getByRole('button', { name: 'Restart Aura' }));
    await screen.findByRole('alertdialog');
    expect(stayedCallback?.unsaved()).toBe(unsaved);
  });

  // The header's room for a close button would push the words off centre, and there is none.
  it('centres the words', async () => {
    render(<RestartAuraControl ask={false} />);
    fireEvent.click(screen.getByRole('button', { name: 'Restart Aura' }));
    const overlay = await screen.findByRole('alertdialog');
    const header = overlay.querySelector('[data-slot=dialog-header]');
    expect(header?.classList).toContain('pr-0');
    expect(header?.classList).not.toContain('pr-10');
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
