import { DEFAULT_DENSITY, isDensity, type Density } from './density';

export const THEME_STORAGE_KEY = 'aura.theme';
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

function isThemeChoice(value: string | null): value is ThemeChoice {
  return value !== null && (THEME_CHOICES as readonly string[]).includes(value);
}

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
  const stored = read(THEME_STORAGE_KEY);
  return isThemeChoice(stored) ? stored : DEFAULT_THEME;
}

/** The theme in force. index.html reads the same rule before React is there. */
export function getTheme(): Theme {
  const choice = getThemeChoice();
  if (choice !== 'system') return choice;
  return window.matchMedia(DEVICE_DARK).matches ? 'dark' : 'light';
}

function paint(): void {
  document.documentElement.setAttribute('data-theme', getTheme());
}

function announce(): void {
  paint();
  for (const listener of listeners) listener();
}

function followDevice(): void {
  if (getThemeChoice() === 'system') paint();
}

function followOtherTab(event: StorageEvent): void {
  if (event.key !== THEME_STORAGE_KEY && event.key !== null) return;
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
    localStorage.setItem(THEME_STORAGE_KEY, choice);
    unkept = undefined;
  } catch {
    unkept = choice;
  }
  announce();
}
