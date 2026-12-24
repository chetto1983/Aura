import { describe, expect, it } from 'vitest';
import { render, screen } from '@testing-library/react';
import { SecretInput } from '../secret-input';

describe('SecretInput', () => {
  it('keeps the reveal control at an exact 44px target', () => {
    render(<SecretInput showLabel="Show token" hideLabel="Hide token" />);

    const toggle = screen.getByRole('button', { name: 'Show token' });
    expect(toggle.className).toContain('min-h-[44px]');
    expect(toggle.className).toContain('w-[44px]');
  });

  // Seen on 2026-12-24: Chrome put the saved Aura account in a connector's header and token fields.
  it('takes no password the browser has saved, unless the field asks for one', () => {
    const { rerender } = render(
      <SecretInput aria-label="Token" showLabel="Show" hideLabel="Hide" />,
    );
    expect(screen.getByLabelText('Token').getAttribute('autocomplete')).toBe('new-password');

    rerender(
      <SecretInput
        aria-label="Token"
        showLabel="Show"
        hideLabel="Hide"
        autoComplete="current-password"
      />,
    );
    expect(screen.getByLabelText('Token').getAttribute('autocomplete')).toBe('current-password');
  });
});
