import { useState } from 'react';
import { describe, expect, it, vi } from 'vitest';
import { fireEvent, render, screen } from '@testing-library/react';
import { Bell } from 'lucide-react';
import '../../i18n/i18n';
import {
  ActionRow,
  ChoiceRows,
  LinkRow,
  SettingsCard,
  SwitchRow,
  TechnicalDetails,
  ValueRow,
} from '../SettingsRows';

describe('the rows of the settings', () => {
  it('opens from anywhere on a link row, which says its hint and its value', () => {
    const open = vi.fn();
    render(
      <LinkRow icon={Bell} label="Notifications" hint="On this phone" value="On" onOpen={open} />,
    );
    const row = screen.getByRole('button', { name: 'Notifications' });
    expect(row).toHaveAccessibleDescription('On this phone On');
    expect(row).not.toHaveAttribute('aria-current');
    fireEvent.click(screen.getByText('On'));
    expect(open).toHaveBeenCalledOnce();
  });

  it('marks the open one of a list of links', () => {
    render(<LinkRow label="Notifications" current onOpen={vi.fn()} />);
    expect(screen.getByRole('button')).toHaveAttribute('aria-current', 'page');
    expect(screen.getByRole('button')).not.toHaveAttribute('aria-describedby');
  });

  it('turns a switch once, from its sentence as from the switch', () => {
    const change = vi.fn();
    render(<SwitchRow label="Do not disturb" hint="At night" checked={false} onChange={change} />);
    const toggle = screen.getByRole('switch', { name: 'Do not disturb' });
    expect(toggle).toHaveAccessibleDescription('At night');
    fireEvent.click(screen.getByText('At night'));
    expect(change.mock.calls).toEqual([[true]]);
    fireEvent.click(toggle);
    expect(change.mock.calls).toEqual([[true], [true]]);
  });

  it.each([{ busy: true }, { disabled: true }])('does not turn while %j', (state) => {
    const change = vi.fn();
    render(<SwitchRow label="Do not disturb" checked onChange={change} {...state} />);
    fireEvent.click(screen.getByText('Do not disturb'));
    expect(screen.getByRole('switch')).toBeDisabled();
    expect(change).not.toHaveBeenCalled();
  });

  it('says a switch that failed', () => {
    render(<SwitchRow label="Do not disturb" checked error="Not saved" onChange={vi.fn()} />);
    expect(screen.getByRole('alert')).toHaveTextContent('Not saved');
  });

  it('chooses one of many, from its whole row', () => {
    function Channel() {
      const [value, setValue] = useState<'' | 'telegram'>('');
      return (
        <ChoiceRows
          label="Channel"
          value={value}
          options={[
            { value: '', label: 'Ask me' },
            { value: 'telegram', label: 'Telegram' },
          ]}
          onChange={setValue}
        />
      );
    }
    render(<Channel />);
    expect(screen.getByRole('radiogroup', { name: 'Channel' })).toBeInTheDocument();
    expect(screen.getByRole('radio', { name: 'Ask me' })).toBeChecked();
    fireEvent.click(screen.getByText('Telegram'));
    expect(screen.getByRole('radio', { name: 'Telegram' })).toBeChecked();
    expect(screen.getByRole('radio', { name: 'Ask me' })).not.toBeChecked();
  });

  it('names a card, and holds values, actions and the closed details', () => {
    render(
      <SettingsCard title="What tells you">
        <ValueRow label="Aura waits" value="Always" />
        <ActionRow label="Accounts" hint="In Mail">
          <button>Open</button>
        </ActionRow>
        <TechnicalDetails>AURA_X</TechnicalDetails>
      </SettingsCard>,
    );
    const card = screen.getByRole('region', { name: 'What tells you' });
    expect(card).toHaveTextContent('Aura waitsAlways');
    expect(screen.getByRole('button', { name: 'Open' })).toBeInTheDocument();
    const details = screen.getByText('Technical details').closest('details');
    expect(details).not.toHaveAttribute('open');
    fireEvent.click(screen.getByText('Technical details'));
    expect(details).toHaveAttribute('open');
  });
});
