import { describe, expect, it, vi } from 'vitest';
import { fireEvent, render, screen, within } from '@testing-library/react';
import '../../i18n/i18n';
import { UpdateCenterContext, type UpdateCenter } from '../../update/updateCenterContext';
import { MODES, visibleModes, type SurfaceIntent } from '../modes';
import { PhoneDrawer } from '../PhoneDrawer';
import { usePhoneDrawer } from '../phoneDrawerContext';

function Probe() {
  const { more, newChat, onSearching } = usePhoneDrawer();
  return (
    <div>
      {more}
      {newChat}
      <button
        type="button"
        onClick={() => {
          onSearching(true);
        }}
      >
        start searching
      </button>
      <button
        type="button"
        onClick={() => {
          onSearching(false);
        }}
      >
        stop searching
      </button>
    </div>
  );
}

function mount({
  active = 'chat',
  modes = MODES,
  update,
}: {
  active?: SurfaceIntent;
  modes?: readonly SurfaceIntent[];
  update?: string;
} = {}) {
  const calls = { onSelect: vi.fn(), onMore: vi.fn(), onNew: vi.fn() };
  render(
    <UpdateCenterContext.Provider
      value={
        {
          indicatorVisible: update !== undefined,
          status: { state: update },
        } as unknown as UpdateCenter
      }
    >
      <PhoneDrawer active={active} modes={modes} {...calls}>
        <Probe />
      </PhoneDrawer>
    </UpdateCenterContext.Provider>,
  );
  return calls;
}

const pages = () => screen.queryByRole('navigation', { name: 'Modes' });
const names = () =>
  within(screen.getByRole('navigation', { name: 'Modes' }))
    .getAllByRole('button')
    .map((button) => button.textContent);

describe('PhoneDrawer', () => {
  it('lists seven pages in two columns, Documents after the board', () => {
    mount();
    expect(names()).toEqual(['Chat', 'Mail', 'Board', 'Documents', 'CRM', 'Studio', 'Graph']);
    expect(pages()?.className).toContain('grid-cols-2');
  });

  it('shows a member the same seven', () => {
    mount({ modes: visibleModes(MODES, false) });
    expect(names()).toHaveLength(7);
  });

  it('marks the page it is on and goes to the one tapped', () => {
    const { onSelect } = mount({ active: 'crm' });
    expect(screen.getByRole('button', { name: 'CRM' }).getAttribute('aria-current')).toBe('page');
    expect(screen.getByRole('button', { name: 'Chat' }).getAttribute('aria-current')).toBeNull();
    fireEvent.click(screen.getByRole('button', { name: 'Studio' }));
    expect(onSelect).toHaveBeenCalledWith('studio');
  });

  it('hands the list Altro and New chat', () => {
    const { onMore, onNew } = mount();
    fireEvent.click(screen.getByRole('button', { name: 'More' }));
    fireEvent.click(screen.getByRole('button', { name: 'New chat' }));
    expect(onMore).toHaveBeenCalledOnce();
    expect(onNew).toHaveBeenCalledOnce();
  });

  // The same words as the indicator that Altro opens on.
  it.each([
    ['pending', 'More, Update available'],
    ['failed', 'More, Update failed'],
    ['current', 'More, Notice from the last update'],
  ])('says on Altro what the updater has to say: %s', (state, name) => {
    mount({ update: state });
    const more = screen.getByRole('button', { name });
    expect(more.querySelector('span.rounded-full')).toHaveClass('size-[8px]', 'bg-accent-text');
  });

  it('takes the pages away while the list searches, and brings them back', () => {
    mount();
    fireEvent.click(screen.getByRole('button', { name: 'start searching' }));
    expect(pages()).toBeNull();
    fireEvent.click(screen.getByRole('button', { name: 'stop searching' }));
    expect(pages()).not.toBeNull();
  });
});
