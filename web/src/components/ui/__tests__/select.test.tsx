import { useState } from 'react';
import { describe, expect, it, vi } from 'vitest';
import { act, fireEvent, render, screen } from '@testing-library/react';
import { chooseOption } from '../../../test/chooseOption';
import { Select } from '../select';

const OPTIONS = [
  { value: '', label: 'Every action' },
  { value: 'list', label: 'list' },
  { value: 'delete', label: 'delete' },
];

describe('Select', () => {
  it('shows the chosen option and reports a new choice by its value', async () => {
    const onValueChange = vi.fn();
    render(
      <Select aria-label="Action" value="list" onValueChange={onValueChange} options={OPTIONS} />,
    );
    expect(screen.getByRole('combobox', { name: 'Action' }).textContent).toContain('list');
    await chooseOption('Action', 'delete');
    expect(onValueChange).toHaveBeenCalledWith('delete');
  });

  it('updates the visible option when its controlled value changes', () => {
    const onValueChange = vi.fn();
    const { rerender } = render(
      <form>
        <Select
          aria-label="Action"
          value="list"
          onValueChange={onValueChange}
          options={OPTIONS.slice(0, 2)}
        />
      </form>,
    );

    rerender(
      <form>
        <Select
          aria-label="Action"
          value="delete"
          onValueChange={onValueChange}
          options={OPTIONS}
        />
      </form>,
    );

    expect(screen.getByRole('combobox', { name: 'Action' }).textContent).toContain('delete');
    expect(onValueChange).not.toHaveBeenCalled();
  });

  it('keeps an empty value empty, though Radix reserves it', async () => {
    const onValueChange = vi.fn();
    render(<Select aria-label="Action" value="" onValueChange={onValueChange} options={OPTIONS} />);
    expect(screen.getByRole('combobox', { name: 'Action' }).textContent).toContain('Every action');
    await chooseOption('Action', 'list');
    expect(onValueChange).toHaveBeenLastCalledWith('list');
  });

  it('reports the empty option as an empty value', async () => {
    const onValueChange = vi.fn();
    render(
      <Select aria-label="Action" value="list" onValueChange={onValueChange} options={OPTIONS} />,
    );
    await chooseOption('Action', 'Every action');
    expect(onValueChange).toHaveBeenCalledWith('');
  });

  // A caller disables it while the choice is saved, and a disabled button cannot hold the focus.
  describe('that waits for its choice to be saved', () => {
    let saved: () => void;
    function Saving() {
      const [saving, setSaving] = useState(false);
      saved = () => {
        setSaving(false);
      };
      return (
        <>
          <Select
            aria-label="Action"
            value="list"
            disabled={saving}
            onValueChange={() => {
              setSaving(true);
            }}
            options={OPTIONS}
          />
          <button type="button">Elsewhere</button>
        </>
      );
    }
    const closed = () =>
      act(async () => {
        // The menu gives the focus back on a timer of its own.
        await new Promise((resolve) => setTimeout(resolve, 20));
      });

    it('has the focus again afterwards', async () => {
      render(<Saving />);
      await chooseOption('Action', 'delete');
      await closed();
      const trigger = screen.getByRole('combobox', { name: 'Action' });
      expect(trigger).toBeDisabled();
      expect(trigger).not.toHaveFocus();
      act(() => {
        saved();
      });
      expect(trigger).toHaveFocus();
    });

    it('leaves the focus with who has moved on meanwhile', async () => {
      render(<Saving />);
      await chooseOption('Action', 'delete');
      await closed();
      const elsewhere = screen.getByRole('button', { name: 'Elsewhere' });
      elsewhere.focus();
      act(() => {
        saved();
      });
      expect(elsewhere).toHaveFocus();
    });
  });

  it('takes no focus when it is enabled for another reason', () => {
    const { rerender } = render(
      <Select
        aria-label="Action"
        value="list"
        disabled
        onValueChange={vi.fn()}
        options={OPTIONS}
      />,
    );
    fireEvent.click(screen.getByRole('combobox', { name: 'Action' }));
    rerender(<Select aria-label="Action" value="list" onValueChange={vi.fn()} options={OPTIONS} />);
    expect(screen.getByRole('combobox', { name: 'Action' })).not.toHaveFocus();
  });

  it('shows its placeholder until something is chosen, and can be disabled', () => {
    render(
      <Select
        aria-label="Account"
        value=""
        onValueChange={vi.fn()}
        options={[{ value: 'a', label: 'Account A' }]}
        placeholder="Choose an account"
        disabled
      />,
    );
    const trigger = screen.getByRole<HTMLButtonElement>('combobox', { name: 'Account' });
    expect(trigger.textContent).toContain('Choose an account');
    expect(trigger.disabled).toBe(true);
  });
});
