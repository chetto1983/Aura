import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { act, fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import i18n from '../../i18n/i18n';
import { switchableMatchMedia } from '../../test/mediaQuery';
import { ANIMATE_STORAGE_KEY, setAnimate } from '../../theme/animate';
import {
  applyTheme,
  setThemeChoice,
  THEME_FOLLOW_KEY,
  THEME_STORAGE_KEY,
} from '../../theme/applyTheme';
import { ThemeSwitcher } from '../../theme/ThemeSwitcher';
import { AppearancePage } from '../AppearancePage';

const group = (name: string) => screen.getByRole('radiogroup', { name });
const choices = (name: string) =>
  within(group(name))
    .getAllByRole('radio')
    .map((radio) => radio.closest('label')?.textContent);
const radio = (name: string) => screen.getByRole('radio', { name });
const inForce = () => document.documentElement.getAttribute('data-theme');

function draw(deviceDark = true) {
  const device = switchableMatchMedia(deviceDark, '(prefers-color-scheme: dark)');
  vi.stubGlobal('matchMedia', device.matchMedia);
  applyTheme();
  render(
    <>
      <ThemeSwitcher />
      <AppearancePage />
    </>,
  );
  return device;
}

describe('AppearancePage', () => {
  beforeEach(() => {
    localStorage.clear();
  });

  afterEach(async () => {
    vi.unstubAllGlobals();
    setThemeChoice('dark');
    setAnimate(true);
    localStorage.clear();
    await act(() => i18n.changeLanguage('en'));
  });

  it('offers the colours of the device, light and dark, with dark held when nothing is', () => {
    draw(false);
    expect(choices('Colours')).toEqual(['Same as the device', 'Light', 'Dark']);
    expect(radio('Dark')).toBeChecked();
    expect(inForce()).toBe('dark');
  });

  it('applies a theme at once, and the switch of the header shows it', async () => {
    const device = draw(false);
    fireEvent.click(radio('Same as the device'));
    expect(radio('Same as the device')).toBeChecked();
    expect(localStorage.getItem(THEME_FOLLOW_KEY)).toBe('device');
    expect(localStorage.getItem(THEME_STORAGE_KEY)).toBe('light');
    expect(inForce()).toBe('light');
    await waitFor(() => {
      expect(screen.getByRole('button', { name: 'Light theme' })).toHaveAttribute(
        'aria-pressed',
        'true',
      );
    });
    act(() => {
      device.set(true);
    });
    expect(inForce()).toBe('dark');
    expect(radio('Same as the device')).toBeChecked();
  });

  it('leaves the colours of the device when the switch of the header is pressed', () => {
    draw(true);
    fireEvent.click(radio('Same as the device'));
    fireEvent.click(screen.getByRole('button', { name: 'Dark theme' }));
    expect(radio('Dark')).toBeChecked();
    expect(localStorage.getItem(THEME_STORAGE_KEY)).toBe('dark');
  });

  it('changes the language of the page at once, and <html lang> with it', async () => {
    draw();
    expect(choices('Language')).toEqual(['Italiano', 'English']);
    expect(radio('English')).toBeChecked();
    fireEvent.click(radio('Italiano'));
    await waitFor(() => {
      expect(radio('Italiano')).toBeChecked();
    });
    expect(document.documentElement.lang).toBe('it');
    expect(choices('Colori')).toEqual(['Come il dispositivo', 'Chiaro', 'Scuro']);
    expect(group('Lingua')).toBeInTheDocument();
    expect(screen.getByRole('switch', { name: 'Aura si muove' })).toHaveAccessibleDescription(
      'Spegnila se le animazioni ti distraggono.',
    );
  });

  it('stops the animations of Aura at once', () => {
    draw();
    const animate = screen.getByRole('switch', { name: 'Aura moves' });
    expect(animate).toHaveAccessibleDescription('Turn it off if the animations distract you.');
    expect(animate).toBeChecked();
    fireEvent.click(animate);
    expect(animate).not.toBeChecked();
    expect(localStorage.getItem(ANIMATE_STORAGE_KEY)).toBe('off');
  });
});
