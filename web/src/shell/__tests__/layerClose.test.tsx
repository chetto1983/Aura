import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { act, fireEvent, render, screen } from '@testing-library/react';
import { Select } from '../../components/ui/select';
import { Dialog, DialogContent, DialogTitle } from '../../components/ui/dialog';
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuSub,
  DropdownMenuSubContent,
  DropdownMenuSubTrigger,
  DropdownMenuTrigger,
} from '../../components/ui/dropdown-menu';
import { Popover, PopoverContent, PopoverTrigger } from '../../components/ui/popover';
import { closeRequest, liveWatchers, stubCloseWatcher } from './closeWatcherStub';

const OPTIONS = [
  { value: 'auto', label: 'Auto' },
  { value: 'high', label: 'High' },
];

beforeEach(() => {
  stubCloseWatcher();
  Object.defineProperty(window, 'innerWidth', { configurable: true, value: 412 });
});

afterEach(() => {
  vi.unstubAllGlobals();
});

function back() {
  act(() => {
    closeRequest();
  });
}

function resize(width: number) {
  Object.defineProperty(window, 'innerWidth', { configurable: true, value: width });
  act(() => {
    window.dispatchEvent(new Event('resize'));
  });
}

function openSelect(props: { onOpenChange?: (open: boolean) => void } = {}) {
  render(
    <Select
      aria-label="Effort"
      value="auto"
      onValueChange={vi.fn()}
      options={OPTIONS}
      {...props}
    />,
  );
  fireEvent.click(screen.getByRole('combobox', { name: 'Effort' }));
  expect(screen.getByRole('listbox')).toBeTruthy();
}

const list = () => screen.queryByRole('listbox');

describe('Select on a phone', () => {
  // The keyboard leaves as the list takes the focus: the window grows, its width does not.
  it('stays open through a resize of the height alone', () => {
    openSelect();
    resize(412);
    expect(list()).toBeTruthy();
  });

  it('closes when the width changes', () => {
    openSelect();
    resize(412);
    resize(900);
    expect(list()).toBeNull();
  });

  it.each(['Back', 'Escape', 'a choice'])('still closes on %s', (how) => {
    const onOpenChange = vi.fn();
    openSelect({ onOpenChange });
    if (how === 'Back') back();
    else if (how === 'Escape') fireEvent.keyDown(screen.getByRole('listbox'), { key: 'Escape' });
    else fireEvent.click(screen.getByRole('option', { name: 'High' }));
    expect(list()).toBeNull();
    expect(onOpenChange.mock.calls).toEqual([[true], [false]]);
    expect(liveWatchers()).toHaveLength(0);
  });
});

describe('Back over a menu or a popover', () => {
  function menu(props: { open?: boolean; onOpenChange?: (open: boolean) => void }) {
    return (
      <DropdownMenu {...props}>
        <DropdownMenuTrigger>more</DropdownMenuTrigger>
        <DropdownMenuContent>
          <DropdownMenuSub>
            <DropdownMenuSubTrigger>move</DropdownMenuSubTrigger>
            <DropdownMenuSubContent>
              <DropdownMenuItem>archive</DropdownMenuItem>
            </DropdownMenuSubContent>
          </DropdownMenuSub>
        </DropdownMenuContent>
      </DropdownMenu>
    );
  }

  it('one Back closes a menu and its open submenu', () => {
    render(menu({}));
    expect(liveWatchers()).toHaveLength(0);
    fireEvent.keyDown(screen.getByRole('button', { name: 'more' }), { key: 'Enter' });
    fireEvent.keyDown(screen.getByRole('menuitem', { name: 'move' }), { key: 'ArrowRight' });
    expect(screen.getByRole('menuitem', { name: 'archive' })).toBeTruthy();
    expect(liveWatchers()).toHaveLength(1);
    back();
    expect(screen.queryByRole('menu')).toBeNull();
  });

  it('asks a controlled menu to close', () => {
    const onOpenChange = vi.fn();
    render(menu({ open: true, onOpenChange }));
    back();
    expect(onOpenChange.mock.calls).toEqual([[false]]);
  });

  function popover() {
    return (
      <Popover>
        <PopoverTrigger>filter</PopoverTrigger>
        <PopoverContent>fields</PopoverContent>
      </Popover>
    );
  }

  it('closes a popover that keeps its own state', () => {
    render(popover());
    fireEvent.click(screen.getByRole('button', { name: 'filter' }));
    expect(screen.getByText('fields')).toBeTruthy();
    back();
    expect(screen.queryByText('fields')).toBeNull();
    expect(liveWatchers()).toHaveLength(0);
  });

  it('closes the popover over a dialog first, and leaves the dialog', () => {
    const onDialog = vi.fn();
    render(
      <Dialog open onOpenChange={onDialog}>
        <DialogContent aria-describedby={undefined}>
          <DialogTitle>Edit</DialogTitle>
          {popover()}
        </DialogContent>
      </Dialog>,
    );
    fireEvent.click(screen.getByRole('button', { name: 'filter' }));
    back();
    expect(screen.queryByText('fields')).toBeNull();
    expect(onDialog).not.toHaveBeenCalled();
    back();
    expect(onDialog.mock.calls).toEqual([[false]]);
  });
});
