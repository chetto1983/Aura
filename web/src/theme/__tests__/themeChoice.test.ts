import { readFileSync } from 'node:fs';
import { resolve } from 'node:path';
import { act, renderHook, waitFor } from '@testing-library/react';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { switchableMatchMedia } from '../../test/mediaQuery';
import {
  applyTheme,
  getTheme,
  getThemeChoice,
  setThemeChoice,
  THEME_STORAGE_KEY,
  type ThemeChoice,
} from '../applyTheme';
import { useThemeChoice, useThemeMode } from '../useThemeMode';

const DEVICE_DARK = '(prefers-color-scheme: dark)';

/** Aura loaded on a device whose colours a test switches. */
function load(deviceDark: boolean) {
  const device = switchableMatchMedia(deviceDark, DEVICE_DARK);
  vi.stubGlobal('matchMedia', device.matchMedia);
  applyTheme();
  return device;
}

const inForce = () => document.documentElement.getAttribute('data-theme');

function refuse(method: 'getItem' | 'setItem') {
  vi.spyOn(Storage.prototype, method).mockImplementation(() => {
    throw new Error('denied');
  });
}

function fromAnotherTab(choice: ThemeChoice) {
  localStorage.setItem(THEME_STORAGE_KEY, choice);
  window.dispatchEvent(new StorageEvent('storage', { key: THEME_STORAGE_KEY }));
}

afterEach(() => {
  vi.restoreAllMocks();
  vi.unstubAllGlobals();
  setThemeChoice('dark'); // drops what a refused write left in the module
  localStorage.clear();
});

describe('the choice of theme', () => {
  it.each([null, 'solarized'])('is dark with %s stored, on a light device too', (stored) => {
    if (stored !== null) localStorage.setItem(THEME_STORAGE_KEY, stored);
    load(false);
    expect(getThemeChoice()).toBe('dark');
    expect(inForce()).toBe('dark');
  });

  it.each([
    [true, 'dark'],
    [false, 'light'],
  ] as const)('follows a device that is dark: %s at load', (dark, theme) => {
    localStorage.setItem(THEME_STORAGE_KEY, 'system');
    load(dark);
    expect(getTheme()).toBe(theme);
    expect(inForce()).toBe(theme);
  });

  it('follows the device while Aura is open', () => {
    localStorage.setItem(THEME_STORAGE_KEY, 'system');
    const device = load(true);
    device.set(false);
    expect(inForce()).toBe('light');
    device.set(true);
    expect(inForce()).toBe('dark');
  });

  it.each(['light', 'dark'] as const)('stops following once %s is chosen', (choice) => {
    localStorage.setItem(THEME_STORAGE_KEY, 'system');
    const device = load(choice === 'light');
    setThemeChoice(choice);
    expect(inForce()).toBe(choice);
    device.set(choice !== 'light');
    device.set(choice === 'light');
    device.set(choice !== 'light');
    expect(inForce()).toBe(choice);
    expect(localStorage.getItem(THEME_STORAGE_KEY)).toBe(choice);
  });

  it('tells the choice and the theme in force apart', async () => {
    const device = load(true);
    const { result } = renderHook(() => [useThemeChoice(), useThemeMode()] as const);
    act(() => {
      setThemeChoice('system');
    });
    await waitFor(() => {
      expect(result.current).toEqual(['system', 'dark']);
    });
    act(() => {
      device.set(false);
    });
    await waitFor(() => {
      expect(result.current).toEqual(['system', 'light']);
    });
  });

  it('takes a choice made in another tab', () => {
    load(true);
    const { result } = renderHook(() => useThemeChoice());
    act(() => {
      fromAnotherTab('light');
    });
    expect(result.current).toBe('light');
    expect(inForce()).toBe('light');
  });

  it('leaves the theme alone for what another tab writes elsewhere', () => {
    load(true);
    localStorage.setItem(THEME_STORAGE_KEY, 'light');
    window.dispatchEvent(new StorageEvent('storage', { key: 'aura.animate' }));
    expect(inForce()).toBe('dark');
  });

  it.each([
    ['reads and writes', ['getItem', 'setItem']],
    ['writes', ['setItem']],
  ] as const)('keeps a choice for this tab when storage refuses %s', (_what, refused) => {
    for (const method of refused) refuse(method);
    load(false);
    const { result } = renderHook(() => useThemeChoice());
    expect(result.current).toBe('dark');
    act(() => {
      setThemeChoice('system');
    });
    expect(result.current).toBe('system');
    expect(inForce()).toBe('light');
  });
});

// index.html stamps the theme before React is there, with its own copy of the rule.
describe('the script of index.html', () => {
  const html = readFileSync(resolve(__dirname, '../../../index.html'), 'utf8');
  const script = /<script>([\s\S]*?)<\/script>/.exec(html)?.[1] ?? '';

  it.each([
    [null, false, 'dark'],
    ['solarized', false, 'dark'],
    ['light', true, 'light'],
    ['dark', false, 'dark'],
    ['system', true, 'dark'],
    ['system', false, 'light'],
  ] as const)('stamps %s on a dark device: %s as %s', (stored, dark, theme) => {
    if (stored !== null) localStorage.setItem(THEME_STORAGE_KEY, stored);
    vi.stubGlobal('matchMedia', switchableMatchMedia(dark, DEVICE_DARK).matchMedia);
    document.documentElement.removeAttribute('data-theme');
    // oxlint-disable-next-line typescript/no-implied-eval -- the page's own script, run as the browser runs it
    const stamp = new Function(script) as () => void;
    stamp();
    expect(inForce()).toBe(theme);
  });
});
