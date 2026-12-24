import { readFileSync } from 'node:fs';
import { resolve } from 'node:path';
import { act, renderHook, waitFor } from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import tokens from '../../../tokens/tokens.json';
import { switchableMatchMedia } from '../../test/mediaQuery';
import {
  applyTheme,
  getTheme,
  getThemeChoice,
  setThemeChoice,
  THEME_FOLLOW_KEY,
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
// Gofer's page reads this key, as light or dark, and follows its storage event.
const stored = () => localStorage.getItem(THEME_STORAGE_KEY);
const barColour = () => document.querySelector('meta[name="theme-color"]')?.getAttribute('content');

function follows(theme: 'light' | 'dark') {
  localStorage.setItem(THEME_FOLLOW_KEY, 'device');
  localStorage.setItem(THEME_STORAGE_KEY, theme);
}

function refuse(method: 'getItem' | 'setItem') {
  vi.spyOn(Storage.prototype, method).mockImplementation(() => {
    throw new Error('denied');
  });
}

function fromAnotherTab(choice: ThemeChoice) {
  if (choice === 'system') follows('dark');
  else {
    localStorage.removeItem(THEME_FOLLOW_KEY);
    localStorage.setItem(THEME_STORAGE_KEY, choice);
  }
  window.dispatchEvent(new StorageEvent('storage', { key: THEME_STORAGE_KEY }));
}

beforeEach(() => {
  document.head.innerHTML = '<meta name="theme-color" content="" />';
});

afterEach(() => {
  vi.restoreAllMocks();
  vi.unstubAllGlobals();
  setThemeChoice('dark'); // drops what a refused write left in the module
  localStorage.clear();
});

describe('the choice of theme', () => {
  // 'system' is what a first build of this page stored.
  it.each([null, 'solarized', 'system'])(
    'is dark with %s stored, on a light device too',
    (value) => {
      if (value !== null) localStorage.setItem(THEME_STORAGE_KEY, value);
      load(false);
      expect(getThemeChoice()).toBe('dark');
      expect(inForce()).toBe('dark');
      expect(stored()).toBe(value);
    },
  );

  it.each([
    [true, 'dark'],
    [false, 'light'],
  ] as const)('follows a device that is dark: %s at load', (dark, theme) => {
    // The device changed while Aura was closed.
    follows(dark ? 'light' : 'dark');
    load(dark);
    expect(getThemeChoice()).toBe('system');
    expect(getTheme()).toBe(theme);
    expect(inForce()).toBe(theme);
    expect(stored()).toBe(theme);
    expect(barColour()).toBe(tokens.color[theme].bg);
  });

  it('follows the device while Aura is open, and keeps the theme in force stored', () => {
    follows('dark');
    const device = load(true);
    device.set(false);
    expect(inForce()).toBe('light');
    expect(stored()).toBe('light');
    expect(barColour()).toBe(tokens.color.light.bg);
    device.set(true);
    expect(inForce()).toBe('dark');
    expect(stored()).toBe('dark');
    expect(barColour()).toBe(tokens.color.dark.bg);
  });

  it('stores the theme in force beside the choice to follow', () => {
    load(false);
    setThemeChoice('system');
    expect(stored()).toBe('light');
    expect(localStorage.getItem(THEME_FOLLOW_KEY)).toBe('device');
    setThemeChoice('dark');
    expect(stored()).toBe('dark');
    expect(localStorage.getItem(THEME_FOLLOW_KEY)).toBeNull();
  });

  // The other tab wrote the keys already; two tabs answering each other would never stop.
  it('writes nothing when another tab changed the choice', () => {
    load(false);
    follows('dark');
    const write = vi.spyOn(Storage.prototype, 'setItem');
    window.dispatchEvent(new StorageEvent('storage', { key: THEME_FOLLOW_KEY }));
    expect(inForce()).toBe('light');
    expect(write).not.toHaveBeenCalled();
  });

  it('keeps the old choice whole when storage refuses to leave the device', () => {
    follows('dark');
    load(true);
    refuse('setItem');
    setThemeChoice('light');
    expect(inForce()).toBe('light');
    expect(localStorage.getItem(THEME_FOLLOW_KEY)).toBe('device');
    expect(stored()).toBe('dark');
  });

  it.each(['light', 'dark'] as const)('stops following once %s is chosen', (choice) => {
    follows('dark');
    const device = load(choice === 'light');
    setThemeChoice(choice);
    expect(inForce()).toBe(choice);
    device.set(choice !== 'light');
    device.set(choice === 'light');
    device.set(choice !== 'light');
    expect(inForce()).toBe(choice);
    expect(stored()).toBe(choice);
    expect(barColour()).toBe(tokens.color[choice].bg);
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

  function stamp(dark: boolean) {
    vi.stubGlobal('matchMedia', switchableMatchMedia(dark, DEVICE_DARK).matchMedia);
    document.documentElement.removeAttribute('data-theme');
    // oxlint-disable-next-line typescript/no-implied-eval -- the page's own script, run as the browser runs it
    const run = new Function(script) as () => void;
    run();
  }

  it.each([
    [null, false, false, 'dark'],
    ['solarized', false, false, 'dark'],
    ['system', false, false, 'dark'],
    ['light', false, true, 'light'],
    ['dark', false, false, 'dark'],
    ['light', true, true, 'dark'],
    ['dark', true, false, 'light'],
    [null, true, false, 'light'],
  ] as const)(
    'stamps %s, following: %s, on a dark device: %s, as the store reads it',
    (value, following, dark, theme) => {
      if (value !== null) localStorage.setItem(THEME_STORAGE_KEY, value);
      if (following) localStorage.setItem(THEME_FOLLOW_KEY, 'device');
      stamp(dark);
      expect(inForce()).toBe(theme);
      expect(barColour()).toBe(tokens.color[theme].bg);
      expect(getTheme()).toBe(theme);
    },
  );

  it('follows no device for a follow key it does not know, as the store reads it', () => {
    localStorage.setItem(THEME_FOLLOW_KEY, 'yes');
    localStorage.setItem(THEME_STORAGE_KEY, 'light');
    stamp(true);
    expect(inForce()).toBe('light');
    expect(getTheme()).toBe('light');
  });

  it('stamps dark where storage throws, as the store reads it', () => {
    refuse('getItem');
    stamp(false);
    expect(inForce()).toBe('dark');
    expect(getTheme()).toBe('dark');
  });
});
