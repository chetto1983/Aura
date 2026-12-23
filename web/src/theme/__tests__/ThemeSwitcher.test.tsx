import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { act, fireEvent, render, screen, waitFor } from '@testing-library/react';
import '../../i18n/i18n';
import { switchableMatchMedia } from '../../test/mediaQuery';
import { applyTheme, setThemeChoice, THEME_FOLLOW_KEY, THEME_STORAGE_KEY } from '../applyTheme';
import { ThemeSwitcher } from '../ThemeSwitcher';

const button = (name: 'Light theme' | 'Dark theme') => screen.getByRole('button', { name });
const pressed = async (name: 'Light theme' | 'Dark theme') => {
  await waitFor(() => {
    expect(button(name)).toHaveAttribute('aria-pressed', 'true');
  });
  const other = name === 'Light theme' ? 'Dark theme' : 'Light theme';
  expect(button(other)).toHaveAttribute('aria-pressed', 'false');
};

describe('ThemeSwitcher', () => {
  beforeEach(() => {
    localStorage.clear();
    document.documentElement.setAttribute('data-theme', 'dark');
  });

  afterEach(() => {
    vi.unstubAllGlobals();
    localStorage.clear();
    document.documentElement.removeAttribute('data-theme');
  });

  it('switches between light and dark themes with persisted state', async () => {
    render(<ThemeSwitcher />);

    expect(button('Light theme').getAttribute('data-slot')).toBe('button');
    expect(button('Light theme').className).toContain('h-[32px]');
    expect(button('Dark theme').className).toContain('min-h-[32px]');
    fireEvent.click(button('Light theme'));
    expect(localStorage.getItem(THEME_STORAGE_KEY)).toBe('light');
    expect(document.documentElement.getAttribute('data-theme')).toBe('light');
    await pressed('Light theme');

    fireEvent.click(button('Dark theme'));
    expect(localStorage.getItem(THEME_STORAGE_KEY)).toBe('dark');
    expect(document.documentElement.getAttribute('data-theme')).toBe('dark');
    await pressed('Dark theme');
  });

  it('shows a theme chosen elsewhere in the page', async () => {
    render(<ThemeSwitcher />);
    act(() => {
      setThemeChoice('light');
    });
    await pressed('Light theme');
  });

  it('shows the theme of the device while it is followed, and leaves it when pressed', async () => {
    const device = switchableMatchMedia(true, '(prefers-color-scheme: dark)');
    vi.stubGlobal('matchMedia', device.matchMedia);
    localStorage.setItem(THEME_FOLLOW_KEY, 'device');
    applyTheme();
    render(<ThemeSwitcher />);
    await pressed('Dark theme');
    act(() => {
      device.set(false);
    });
    await pressed('Light theme');

    // The button of the theme already shown is a choice too.
    fireEvent.click(button('Light theme'));
    expect(localStorage.getItem(THEME_STORAGE_KEY)).toBe('light');
    expect(localStorage.getItem(THEME_FOLLOW_KEY)).toBeNull();
    act(() => {
      device.set(true);
    });
    await pressed('Light theme');
  });
});
