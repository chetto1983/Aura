import { describe, expect, it } from 'vitest';
import { render, screen } from '@testing-library/react';
import { Checkbox } from '../checkbox';

describe('Checkbox', () => {
  it('keeps a compact 32px hit target around a 16px visual box', () => {
    render(<Checkbox aria-label="Include archived" />);

    const checkbox = screen.getByRole('checkbox', { name: 'Include archived' });
    expect(checkbox.className).toContain('size-[32px]');
    expect(checkbox.querySelector('[aria-hidden="true"]')?.className).toContain('size-4');
  });

  it('shows a dash, not a tick, when only some are selected', () => {
    const { rerender } = render(<Checkbox aria-label="Select all" checked="indeterminate" />);
    const icon = () => screen.getByRole('checkbox', { name: 'Select all' }).querySelector('svg');
    expect(icon()).toHaveClass('lucide-minus');

    rerender(<Checkbox aria-label="Select all" checked />);
    expect(icon()).toHaveClass('lucide-check');
  });
});
