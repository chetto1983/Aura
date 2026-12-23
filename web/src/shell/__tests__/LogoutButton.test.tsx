import { describe, expect, it, vi } from 'vitest';
import { fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import '../../i18n/i18n';
import { LogoutButton } from '../LogoutButton';

function mount(pending = false) {
  const onLogout = vi.fn();
  render(<LogoutButton pending={pending} onLogout={onLogout} />);
  return { onLogout, button: screen.getByRole('button', { name: 'Sign out' }) };
}

function question() {
  return screen.getByRole('dialog', { name: 'Sign out of Aura?' });
}

describe('LogoutButton', () => {
  it('a press asks and signs nobody out', () => {
    const { onLogout, button } = mount();
    fireEvent.click(button);
    expect(question()).toBeTruthy();
    expect(onLogout).not.toHaveBeenCalled();
  });

  it.each(['Stay', 'Escape'])('%s keeps the session and gives focus back', async (how) => {
    const { onLogout, button } = mount();
    button.focus();
    fireEvent.click(button);
    const stay = within(question()).getByRole('button', { name: 'Stay' });
    if (how === 'Stay') fireEvent.click(stay);
    else fireEvent.keyDown(stay, { key: 'Escape' });
    await waitFor(() => {
      expect(screen.queryByRole('dialog')).toBeNull();
      expect(document.activeElement).toBe(button);
    });
    expect(onLogout).not.toHaveBeenCalled();
  });

  it('confirming signs out once, however fast the second press', () => {
    const { onLogout, button } = mount();
    fireEvent.click(button);
    const confirm = within(question()).getByRole('button', { name: 'Sign out' });
    fireEvent.click(confirm);
    fireEvent.click(confirm);
    expect(onLogout).toHaveBeenCalledTimes(1);
  });

  it('asks again after a sign-out the server refused', () => {
    const { onLogout, button } = mount();
    for (let attempt = 0; attempt < 2; attempt += 1) {
      fireEvent.click(button);
      fireEvent.click(within(question()).getByRole('button', { name: 'Sign out' }));
    }
    expect(onLogout).toHaveBeenCalledTimes(2);
  });

  it('is disabled while the sign-out is pending', () => {
    const { button } = mount(true);
    expect((button as HTMLButtonElement).disabled).toBe(true);
    expect(button.getAttribute('aria-busy')).toBe('true');
    fireEvent.click(button);
    expect(screen.queryByRole('dialog')).toBeNull();
  });
});
