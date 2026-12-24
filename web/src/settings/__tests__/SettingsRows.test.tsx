import { useState } from 'react';
import { describe, expect, it, vi } from 'vitest';
import { fireEvent, render, screen } from '@testing-library/react';
import { Bell } from 'lucide-react';
import { MemoryRouter } from 'react-router';
import '../../i18n/i18n';
import {
  ActionRow,
  AnchorRow,
  CardAlert,
  ChoiceRows,
  LinkRow,
  PressRow,
  SettingsCard,
  SwitchRow,
  TechnicalDetailsCard,
  TextRow,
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

  it('names a card, and holds values and actions', () => {
    render(
      <SettingsCard title="What tells you">
        <ValueRow label="Aura waits" value="Always" />
        <ActionRow label="Accounts" hint="In Mail">
          <button>Open</button>
        </ActionRow>
      </SettingsCard>,
    );
    const card = screen.getByRole('region', { name: 'What tells you' });
    expect(card).toHaveTextContent('Aura waitsAlways');
    expect(screen.getByRole('button', { name: 'Open' })).toBeInTheDocument();
  });

  it('says under a card what holds for all of it', () => {
    render(
      <SettingsCard title="Your rules" hint="A rule wins">
        <TextRow>No rules.</TextRow>
      </SettingsCard>,
    );
    const card = screen.getByRole('region', { name: 'Your rules' });
    expect(card).toHaveTextContent('No rules.A rule wins');
  });

  it('presses a whole row, and not while it is busy', () => {
    const press = vi.fn();
    const { rerender } = render(<PressRow label="Revoke all" tone="danger" onPress={press} />);
    fireEvent.click(screen.getByRole('button', { name: 'Revoke all' }));
    expect(press).toHaveBeenCalledOnce();
    rerender(<PressRow label="Revoke all" busy onPress={press} />);
    expect(screen.getByRole('button', { name: 'Revoke all' })).toBeDisabled();
    expect(screen.getByRole('button')).toHaveAttribute('aria-busy', 'true');
  });

  it('leaves the cockpit by a plain link', () => {
    render(<AnchorRow label="Open Mail" hint="Accounts live there" to="/mail/" />, {
      wrapper: MemoryRouter,
    });
    const link = screen.getByRole('link', { name: 'Open Mail' });
    expect(link).toHaveAttribute('href', '/mail/');
    expect(link).toHaveAccessibleDescription('Accounts live there');
  });

  // Our words break between words only; a name the server holds may break anywhere.
  it('breaks a name anywhere, and our own words and values never inside one', () => {
    render(
      <>
        <ActionRow label="server__a_very_long_tool_name" data>
          <button>Clear</button>
        </ActionRow>
        <ValueRow label="Notifications" value="Not available here" />
      </>,
    );
    expect(screen.getByText('server__a_very_long_tool_name')).toHaveClass('wrap-anywhere');
    const value = screen.getByText('Not available here');
    expect(value).toHaveClass('min-w-min');
    expect(value).not.toHaveClass('break-words');
    expect(screen.getByText('Notifications')).not.toHaveClass('wrap-anywhere');
  });
});

describe('the card of technical details', () => {
  const details = () => screen.getByText('Technical details').closest('details');

  it('is a card of its own, closed until it is asked for', () => {
    render(<TechnicalDetailsCard>AURA_X</TechnicalDetailsCard>);
    expect(details()?.parentElement).toHaveClass('rounded-lg');
    expect(details()).not.toHaveAttribute('open');
    fireEvent.click(screen.getByText('Technical details'));
    expect(details()).toHaveAttribute('open');
  });

  it('says on its row how things stand, still closed', () => {
    render(
      <TechnicalDetailsCard hint="Provider apps" value="1 of 3">
        AURA_X
      </TechnicalDetailsCard>,
    );
    const summary = details()?.querySelector('summary');
    expect(summary).toHaveTextContent('Technical detailsProvider apps1 of 3');
    expect(details()).not.toHaveAttribute('open');
  });
});

describe('a failure said inside a card', () => {
  it('has no border of its own, and leaves the card its line', () => {
    render(<CardAlert>Not saved</CardAlert>);
    const alert = screen.getByRole('alert');
    expect(alert).toHaveTextContent('Not saved');
    expect(alert).toHaveClass('border-0');
    expect(alert.parentElement).not.toHaveAttribute('class');
  });
});
