import type { ReactElement } from 'react';
import { describe, expect, it, vi } from 'vitest';
import { fireEvent, render, screen, waitFor } from '@testing-library/react';
import { createMemoryRouter } from 'react-router';
import { RouterProvider } from 'react-router/dom';
import '../../../i18n/i18n';
import { ALL_SETTINGS } from '../../modelSettingsDefs';
import type { LoadedState, ModelSettingsState } from '../../modelSettingsState';
import { SettingsForm } from '../SettingsForm';
import { TechnicalNames } from '../TechnicalNames';

// What a page with a route asks of the shared parts, which Spesa has none of.

const loaded: LoadedState = {
  rows: {},
  values: { AURA_LLM_MODEL: 'b' },
  initial: { AURA_LLM_MODEL: 'a' },
  restartRequired: false,
  restartKeys: [],
  restartSupported: false,
};

function state(extra: Partial<ModelSettingsState> = {}): ModelSettingsState {
  return {
    loaded,
    loadStatus: 'ready',
    routes: [],
    saving: false,
    resetting: undefined,
    saved: undefined,
    saveError: undefined,
    resetError: undefined,
    dirtyKeys: ['AURA_LLM_MODEL'],
    reload: vi.fn(),
    setValue: vi.fn(),
    save: vi.fn(() => Promise.resolve()),
    finish: vi.fn(),
    resetSetting: vi.fn(),
    routeApplied: vi.fn(),
    rereadRestart: vi.fn(),
    ...extra,
  };
}

function draw(element: ReactElement) {
  render(<RouterProvider router={createMemoryRouter([{ path: '*', element }])} />);
}

const save = () => screen.getByRole('button', { name: 'Save' });

describe('SettingsForm', () => {
  // A save that holds the route completes nothing, and still has to be followed.
  it('saves holding the route, and calls back once the save has answered', async () => {
    const settings = state();
    const afterSave = vi.fn();
    draw(
      <SettingsForm settings={settings} holdRoute afterSave={afterSave}>
        fields
      </SettingsForm>,
    );
    fireEvent.click(save());
    expect(settings.save).toHaveBeenCalledWith(undefined, true);
    await waitFor(() => {
      expect(afterSave).toHaveBeenCalledTimes(1);
    });
  });

  it('saves nothing while blocked', () => {
    draw(
      <SettingsForm settings={state()} blocked>
        fields
      </SettingsForm>,
    );
    expect(save()).toBeDisabled();
  });

  it('says that a held route waits, though it is still unsaved', () => {
    draw(
      <SettingsForm settings={state({ saved: { written: [], routeHeld: true } })}>x</SettingsForm>,
    );
    expect(screen.getByRole('status')).toHaveTextContent(/except the choice of the model/);
  });
});

describe('TechnicalNames', () => {
  // The daemon writes the embedding route only as a set, and the provider moves with its route.
  it('offers no reset for a row that cannot be restored alone', () => {
    const row = {
      label: '',
      kind: 'string' as const,
      secret: false,
      value: 'x',
      has_value: true,
      overridden: true,
      applied: 'boot' as const,
    };
    const rows = Object.fromEntries(ALL_SETTINGS.map((def) => [def.key, { ...row, key: def.key }]));
    draw(<TechnicalNames defs={ALL_SETTINGS} settings={state({ loaded: { ...loaded, rows } })} />);
    expect(screen.getAllByRole('button', { name: /^Reset / })).toHaveLength(
      ALL_SETTINGS.length - 8,
    );
    expect(screen.queryByRole('button', { name: 'Reset Embedding model' })).toBeNull();
    for (const name of ['Service', 'Model', 'Address']) {
      expect(screen.queryByRole('button', { name: `Reset ${name}` })).toBeNull();
    }
  });
});
