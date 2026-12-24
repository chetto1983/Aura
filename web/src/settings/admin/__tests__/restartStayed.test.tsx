import { afterEach, describe, expect, it, vi } from 'vitest';
import { act, fireEvent, screen, within } from '@testing-library/react';
import * as models from './modelsHarness';
import * as services from './servicesHarness';

// A restart while something is edited: the browser asks before the reload, and "stay" leaves the
// page up. Here the reload does nothing, which is what "stay" looks like to the page.

vi.mock('../../restartAura', async (original) => {
  const real = await original<typeof import('../../restartAura')>();
  return { ...real, browserRestartDeps: { ...real.browserRestartDeps, reload: () => undefined } };
});

const WAITING = 'A change is waiting for Aura to restart.';

/** Past the polls that see Aura back, and the moment the page is given to leave. */
async function comeBack() {
  await act(async () => {
    await vi.advanceTimersByTimeAsync(15_000);
  });
}

async function press(...names: string[]) {
  for (const name of names) {
    fireEvent.click(screen.getByRole('button', { name }));
    await act(async () => {
      await vi.advanceTimersByTimeAsync(0);
    });
  }
}

afterEach(() => {
  vi.useRealTimers();
  vi.unstubAllGlobals();
});

describe('a restart whose reload is refused', () => {
  it('closes on Services, with the edit kept and nothing waiting any more', async () => {
    const server = services.serve({ restartRequired: true });
    services.draw();
    await services.ready();
    services.technical();
    fireEvent.click(services.radio('Off', 'Decision model route'));

    vi.useFakeTimers();
    await press('Restart Aura', 'Restart');
    expect(screen.getByRole('alertdialog')).toBeTruthy();
    await comeBack();

    expect(screen.queryByRole('alertdialog')).toBeNull();
    expect(screen.queryByText(WAITING)).toBeNull();
    expect(services.radio('Off', 'Decision model route')).toBeChecked();
    expect(services.saveButton()).toBeEnabled();
    expect(server.puts).toEqual([]);
  });

  it('asks the services again, which restarted too', async () => {
    services.serve({ restartRequired: true });
    services.draw();
    await services.ready();
    services.technical();
    fireEvent.click(services.radio('Off', 'Decision model route'));
    const asked = () =>
      vi.mocked(fetch).mock.calls.filter(([url]) => url === '/api/admin/sidecars').length;

    vi.useFakeTimers();
    await press('Restart Aura', 'Restart');
    const before = asked();
    await comeBack();

    expect(asked()).toBeGreaterThan(before);
  });

  // With nothing to lose the browser does not ask: the page is leaving, however slowly.
  it('waits for the reload when nothing is unsaved', async () => {
    services.serve({ restartRequired: true });
    services.draw();
    await services.ready();

    vi.useFakeTimers();
    await press('Restart Aura', 'Restart');
    await comeBack();

    expect(screen.getByRole('alertdialog')).toBeTruthy();
  });

  it('closes on Models, with the edit kept and nothing waiting any more', async () => {
    const server = models.serve({ restartRequired: true });
    models.draw();
    await models.ready();
    models.choose("On Aura's computer");

    vi.useFakeTimers();
    await press('Restart Aura', 'Restart');
    await comeBack();

    expect(screen.queryByRole('alertdialog')).toBeNull();
    expect(screen.queryByText(WAITING)).toBeNull();
    expect(models.combo('Model')).toHaveTextContent('local-model');
    expect(models.saveButton()).toBeEnabled();
    expect(server.puts).toEqual([]);
  });

  it('stops saying Aura is restarting on a new route, with the edit kept', async () => {
    services.serve({ applied: { restarting: true, restart_required: false } });
    services.draw();
    await services.ready();
    services.technical();
    fireEvent.click(services.radio('Off', 'Decision model route'));
    fireEvent.change(screen.getByLabelText('Embedding base URL'), {
      target: { value: 'http://other:8081' },
    });
    fireEvent.click(screen.getByRole('button', { name: 'Preview change' }));
    const card = await screen.findByRole('region', { name: 'What this change does' });
    fireEvent.click(within(card).getByRole('checkbox'));

    vi.useFakeTimers();
    await press('Apply and restart');
    const restarting = 'Aura is restarting on the new route. This page reloads when it is back.';
    expect(screen.getByText(restarting)).toBeTruthy();
    await comeBack();

    expect(screen.queryByText(restarting)).toBeNull();
    expect(services.radio('Off', 'Decision model route')).toBeChecked();
    expect(screen.getByLabelText('Embedding base URL')).toHaveValue('http://other:8081');
    expect(services.saveButton()).toBeEnabled();
  });
});
