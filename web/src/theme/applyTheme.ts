import tokens from '../../tokens/tokens.json';
import { DEFAULT_DENSITY, isDensity, type Density } from './density';

// The theme in force, light or dark, always: Posta's page, on the same origin, reads it as that
// and follows its `storage` event.
export const THEME_STORAGE_KEY = 'aura.theme';
/** Holds 'device' while the device's colours are followed, and is absent otherwise. */
export const THEME_FOLLOW_KEY = 'aura.theme.follow';
export const DENSITY_STORAGE_KEY = 'aura.density';
export const THEMES = ['light', 'dark'] as const;

export type Theme = (typeof THEMES)[number];
/** What the person chose: a theme, or the one of their device. */
export type ThemeChoice = Theme | 'system';
export const THEME_CHOICES: readonly ThemeChoice[] = ['system', ...THEMES];
export const THEME_CHOICE_LABELS: Record<ThemeChoice, string> = {
  system: 'theme.system',
  light: 'settings.appearance.light',
  dark: 'settings.appearance.dark',
};

export const DEFAULT_THEME: Theme = 'dark';

const DEVICE_DARK = '(prefers-color-scheme: dark)';

const listeners = new Set<() => void>();
// A choice storage refused to keep: it lasts until the tab reloads.
let unkept: ThemeChoice | undefined;

function read(key: string): string | null {
  try {
    return localStorage.getItem(key);
  } catch {
    return null;
  }
}

export function getDensity(): Density {
  const stored = read(DENSITY_STORAGE_KEY);
  return isDensity(stored) ? stored : DEFAULT_DENSITY;
}

export function getThemeChoice(): ThemeChoice {
  if (unkept !== undefined) return unkept;
  if (read(THEME_FOLLOW_KEY) === 'device') return 'system';
  return read(THEME_STORAGE_KEY) === 'light' ? 'light' : DEFAULT_THEME;
}

function themeOf(choice: ThemeChoice): Theme {
  if (choice !== 'system') return choice;
  return window.matchMedia(DEVICE_DARK).matches ? 'dark' : 'light';
}

/** The theme in force. index.html reads the same rule before React is there. */
export function getTheme(): Theme {
  return themeOf(getThemeChoice());
}

function paint(): void {
  const theme = getTheme();
  document.documentElement.setAttribute('data-theme', theme);
  // The browser's own bar.
  document
    .querySelector('meta[name="theme-color"]')
    ?.setAttribute('content', tokens.color[theme].bg);
}

function announce(): void {
  paint();
  for (const listener of listeners) listener();
}

// Run by the tab that sees the device change; the other tabs hear of it, and only paint.
function followDevice(): void {
  if (getThemeChoice() !== 'system') return;
  try {
    localStorage.setItem(THEME_STORAGE_KEY, getTheme());
  } catch {
    /* storage unavailable: there is nobody to tell */
  }
  paint();
}

function followOtherTab(event: StorageEvent): void {
  const ours = [THEME_STORAGE_KEY, THEME_FOLLOW_KEY, null].includes(event.key);
  if (!ours) return;
  unkept = undefined;
  announce();
}

export function subscribeThemeChoice(listener: () => void): () => void {
  listeners.add(listener);
  return () => {
    listeners.delete(listener);
  };
}

export function applyTheme(): void {
  paint();
  // The device may have changed while Aura was closed.
  followDevice();
  document.documentElement.setAttribute('data-density', getDensity());
  // Both listen for the life of the page: main.tsx calls this once.
  window.matchMedia(DEVICE_DARK).addEventListener('change', followDevice);
  window.addEventListener('storage', followOtherTab);
}

export function setDensity(density: Density): void {
  try {
    localStorage.setItem(DENSITY_STORAGE_KEY, density);
  } catch {
    /* storage unavailable: fall back to the in-DOM attribute only */
  }
  document.documentElement.setAttribute('data-density', density);
}

export function setThemeChoice(choice: ThemeChoice): void {
  try {
    // Leaving the device, the theme goes first: a storage that refuses it keeps the old choice
    // whole. Both are written before another tab reads either.
    if (choice === 'system') localStorage.setItem(THEME_FOLLOW_KEY, 'device');
    localStorage.setItem(THEME_STORAGE_KEY, themeOf(choice));
    if (choice !== 'system') localStorage.removeItem(THEME_FOLLOW_KEY);
    unkept = undefined;
  } catch {
    unkept = choice;
  }
  announce();
}
