import { afterEach, describe, expect, it, vi } from 'vitest';
import { fireEvent, render, screen } from '@testing-library/react';
import type { ComponentProps } from 'react';
import i18n from '../../i18n/i18n';
import { PhoneBar } from '../PhoneBar';

function mount(props: Partial<ComponentProps<typeof PhoneBar>> = {}) {
  const onMenu = vi.fn();
  const onAura = vi.fn();
  render(
    <PhoneBar
      title="Offerta"
      onMenu={onMenu}
      onAura={onAura}
      updateLabel={undefined}
      pendingCount={0}
      {...props}
    />,
  );
  return { onMenu, onAura };
}

afterEach(async () => {
  await i18n.changeLanguage('en');
});

describe('PhoneBar', () => {
  it('has the menu, the title as the page heading, and Aura last', () => {
    const { onMenu, onAura } = mount();
    expect(screen.getByRole('heading', { level: 1 }).textContent).toBe('Offerta');
    const names = screen
      .getAllByRole('button')
      .map((b) => b.getAttribute('aria-label') ?? b.textContent);
    expect(names).toEqual(['Menu', 'Activity']);
    fireEvent.click(screen.getByRole('button', { name: 'Menu' }));
    fireEvent.click(screen.getByRole('button', { name: 'Activity' }));
    expect(onMenu).toHaveBeenCalledOnce();
    expect(onAura).toHaveBeenCalledOnce();
  });

  it.each([
    ['en', 'Back'],
    ['it', 'Indietro'],
  ])(
    'has the way back in the menu’s place on a page opened from another: %s',
    async (lng, name) => {
      await i18n.changeLanguage(lng);
      const onBack = vi.fn();
      const { onMenu } = mount({ onBack, updateLabel: 'Update available' });
      const [first] = screen.getAllByRole('button');
      expect(first).toHaveAccessibleName(name);
      expect(screen.queryByRole('button', { name: /^Menu/ })).toBeNull();
      fireEvent.click(screen.getByRole('button', { name }));
      expect(onBack).toHaveBeenCalledOnce();
      expect(onMenu).not.toHaveBeenCalled();
    },
  );

  it('makes the title a button with an arrow only when it opens something', () => {
    const onTitle = vi.fn();
    mount({ onTitle });
    const title = screen.getByRole('button', { name: /Offerta.*Conversation actions/ });
    expect(title.querySelector('svg')).not.toBeNull();
    expect(screen.queryByText('An agent is working')).toBeNull();
    fireEvent.click(title);
    expect(onTitle).toHaveBeenCalledOnce();
  });

  it('puts a dot with words on the arrow while an agent works', () => {
    mount({ onTitle: vi.fn(), titleBusy: true });
    expect(screen.getByRole('button', { name: /An agent is working/ })).toBeTruthy();
    expect(screen.getByTestId('title-busy-dot')).toBeTruthy();
  });

  it('cuts a long title and never shrinks Aura', () => {
    const long = 'Offerta per la sostituzione dei quadri elettrici '.repeat(2).slice(0, 90);
    mount({ title: long, onTitle: vi.fn() });
    expect(screen.getByText(long).className).toContain('truncate');
    expect(screen.getByRole('heading', { level: 1 }).className).toContain('min-w-0');
    expect(
      screen.getByRole('button', { name: 'Activity' }).parentElement?.parentElement?.className,
    ).toContain('shrink-0');
  });

  it.each([
    [1, 'Attività, 1 decisione ti aspetta'],
    [3, 'Attività, 3 decisioni ti aspettano'],
  ])('says %i waiting on Aura', async (pendingCount, name) => {
    await i18n.changeLanguage('it');
    mount({ pendingCount });
    expect(screen.getByRole('button', { name })).toBeTruthy();
    expect(screen.getByTestId('pending-count').textContent).toBe(String(pendingCount));
  });

  it('shows no count at zero', () => {
    mount({ pendingCount: 0 });
    expect(screen.queryByTestId('pending-count')).toBeNull();
    expect(screen.getByRole('button', { name: 'Activity' })).toBeTruthy();
  });

  it.each([
    ['en', { updateLabel: 'Update available' }, 'Menu, Update available'],
    ['en', { unread: true }, 'Menu, New'],
    ['en', { unread: true, updateLabel: 'Update failed' }, 'Menu, Update failed, New'],
    ['it', { unread: true, updateLabel: 'Aggiornamento' }, 'Menu, Aggiornamento, Novità'],
  ])(
    'dots the menu button once, at its right end, and says what is behind it: %s %o',
    async (lng, props, name) => {
      await i18n.changeLanguage(lng);
      mount(props);
      const menu = screen.getByRole('button', { name });
      const dots = menu.querySelectorAll('span.rounded-full');
      expect(dots).toHaveLength(1);
      expect(dots[0]).toHaveClass('size-[8px]', 'bg-accent-text', 'right-2.5');
      expect(dots[0]).toHaveAttribute('aria-hidden', 'true');
    },
  );

  it('has no dot with nothing to look at', () => {
    mount();
    const menu = screen.getByRole('button', { name: 'Menu' });
    expect(menu.querySelector('span.rounded-full')).toBeNull();
  });

  it('has the one dot of the cockpit on the title too, while an agent works', () => {
    mount({ onTitle: vi.fn(), titleBusy: true });
    expect(screen.getByTestId('title-busy-dot')).toHaveClass('size-[8px]', 'bg-accent-text');
  });
});
