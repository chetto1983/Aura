import { describe, expect, it, vi } from 'vitest';
import { fireEvent, render, screen } from '@testing-library/react';
import '../../i18n/i18n';
import { UpdateCenterContext, type UpdateCenter } from '../../update/updateCenterContext';
import { MobileAppSidebar } from '../MobileAppSidebar';

function mount(onMore?: () => void, updateWaiting = false) {
  render(
    <UpdateCenterContext.Provider
      value={{ indicatorVisible: updateWaiting } as unknown as UpdateCenter}
    >
      <MobileAppSidebar activeMode="chat" onModeSelect={() => undefined} onMore={onMore}>
        list
      </MobileAppSidebar>
    </UpdateCenterContext.Provider>,
  );
}

describe('MobileAppSidebar', () => {
  it('keeps every page from the phone breakpoint up', () => {
    mount(undefined, true);
    expect(screen.getByRole('button', { name: 'Governance' })).toBeTruthy();
    expect(screen.getByRole('button', { name: 'Settings' })).toBeTruthy();
    expect(screen.queryByRole('button', { name: /^More/ })).toBeNull();
  });

  it('puts Governance and Settings behind More on a phone', () => {
    const onMore = vi.fn();
    mount(onMore);
    expect(screen.queryByRole('button', { name: 'Governance' })).toBeNull();
    expect(screen.queryByRole('button', { name: 'Settings' })).toBeNull();
    fireEvent.click(screen.getByRole('button', { name: 'More' }));
    expect(onMore).toHaveBeenCalledOnce();
  });

  it('says on More that an update waits', () => {
    mount(() => undefined, true);
    expect(screen.getByRole('button', { name: /^More.*Update/ })).toBeTruthy();
  });
});
