import { afterEach, describe, expect, it, vi } from 'vitest';
import { fireEvent, render, screen, within } from '@testing-library/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import '../../i18n/i18n';
import { UpdateCenterContext, type UpdateCenter } from '../../update/updateCenterContext';
import { MoreSheet } from '../MoreSheet';
import { MODES, visibleModes } from '../modes';

const calls: string[] = [];

afterEach(() => {
  calls.length = 0;
});

function mount({ admin = true, update = undefined as UpdateCenter | undefined } = {}) {
  const sheet = (
    <MoreSheet
      open
      onClose={() => calls.push('close')}
      active="chat"
      modes={visibleModes(MODES, admin)}
      onSelect={(mode) => calls.push(mode)}
      logoutPending={false}
      onLogout={() => calls.push('logout')}
    />
  );
  render(
    <QueryClientProvider client={new QueryClient()}>
      <UpdateCenterContext.Provider value={update ?? null}>{sheet}</UpdateCenterContext.Provider>
    </QueryClientProvider>,
  );
  return screen.getByRole('dialog', { name: 'More' });
}

describe('MoreSheet', () => {
  it('holds Governance and Settings, theme, language, status, community and sign-out', () => {
    const sheet = within(mount());
    expect(sheet.getByRole('button', { name: 'Governance' })).toBeTruthy();
    expect(sheet.getByRole('button', { name: 'Settings' })).toBeTruthy();
    expect(sheet.queryByRole('button', { name: 'Chat' })).toBeNull();
    expect(sheet.getByRole('group', { name: 'Theme' })).toBeTruthy();
    expect(sheet.getByRole('group', { name: 'Language' })).toBeTruthy();
    expect(sheet.getByRole('status', { name: /Runtime/ })).toBeTruthy();
    expect(sheet.getByRole('link', { name: /GitHub Discussions/ }).getAttribute('href')).toBe(
      'https://github.com/chetto1983/Aura/discussions',
    );
    expect(sheet.getByRole('button', { name: 'Sign out' })).toBeTruthy();
  });

  it('shows a member no Governance', () => {
    const sheet = within(mount({ admin: false }));
    expect(sheet.queryByRole('button', { name: 'Governance' })).toBeNull();
    expect(sheet.getByRole('button', { name: 'Settings' })).toBeTruthy();
  });

  it.each([
    ['Governance', 'governance'],
    ['Settings', 'settings'],
  ])('closes and goes to %s', (name, mode) => {
    fireEvent.click(within(mount()).getByRole('button', { name }));
    expect(calls).toEqual(['close', mode]);
  });

  it('asks before signing out, over the sheet', () => {
    fireEvent.click(within(mount()).getByRole('button', { name: 'Sign out' }));
    expect(calls).toEqual([]);
    const question = screen.getByRole('dialog', { name: 'Sign out of Aura?' });
    fireEvent.click(within(question).getByRole('button', { name: 'Sign out' }));
    expect(calls).toEqual(['logout']);
  });

  it('opens a waiting update in place of the sheet', () => {
    const openDialog = vi.fn(() => calls.push('update'));
    const update = {
      status: { state: 'available' },
      indicatorVisible: true,
      openDialog,
    } as unknown as UpdateCenter;
    fireEvent.click(within(mount({ update })).getByRole('button', { name: /update/i }));
    expect(calls).toEqual(['update', 'close']);
  });
});
