import { describe, expect, it } from 'vitest';
import { render, screen } from '@testing-library/react';
import { Dialog, DialogContent, DialogDescription, DialogTitle } from '../dialog';
import { Popover, PopoverContent, PopoverTrigger } from '../popover';

// jsdom applies no CSS, so a popover under a dialog's overlay still takes test clicks: the stage
// colour palette shipped unreachable that way (2026-12-06, caught on the live stack). This reads
// the z-index classes Tailwind compiles and compares them.
function layer(element: HTMLElement): number {
  const z = /(?:^|\s)z-(?:\[(\d+)\]|(\d+))(?:\s|$)/.exec(element.className);
  if (z === null) throw new Error(`no z-index on ${element.className}`);
  return Number(z[1] ?? z[2]);
}

describe('PopoverContent', () => {
  it('opens above the dialog it is opened from', () => {
    render(
      <Dialog open>
        <DialogContent>
          <DialogTitle>Fasi</DialogTitle>
          <DialogDescription>Colori</DialogDescription>
          <Popover open>
            <PopoverTrigger>Colore</PopoverTrigger>
            <PopoverContent aria-label="Tavolozza">Verde</PopoverContent>
          </Popover>
        </DialogContent>
      </Dialog>,
    );
    const dialog = screen.getByRole('dialog', { name: 'Fasi' });
    const palette = screen.getByText('Verde');
    expect(layer(palette)).toBeGreaterThan(layer(dialog));
  });
});
