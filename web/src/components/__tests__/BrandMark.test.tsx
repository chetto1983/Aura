import { describe, expect, it } from 'vitest';
import { render, screen } from '@testing-library/react';
import { BrandMark } from '../BrandMark';

// BrandMark draws Aura's Ponte mark inline in the text colour. The polygons are the masters in
// public/brand: this suite pins which one each size gets and how assistive tech meets it.

function drawn(size: number) {
  const { container } = render(<BrandMark size={size} />);
  const svg = container.querySelector('svg');
  if (svg === null) throw new Error('no svg rendered');
  return svg;
}

describe('BrandMark', () => {
  it('draws the 256 master above 16 px', () => {
    const svg = drawn(40);
    expect(svg.getAttribute('viewBox')).toBe('0 0 256 256');
    expect(svg.querySelector('polygon')?.getAttribute('points')).toMatch(
      /^16,219 128,25.01 240,219/,
    );
  });

  it('draws the 16-pixel cut at 16 px and below', () => {
    const svg = drawn(16);
    expect(svg.getAttribute('viewBox')).toBe('0 0 16 16');
    expect(svg.querySelector('polygon')?.getAttribute('points')).toMatch(/^0,15 8,1.14 16,15/);
  });

  it('is decorative without a label', () => {
    const svg = drawn(40);
    expect(svg.getAttribute('aria-hidden')).toBe('true');
    expect(screen.queryByRole('img')).toBeNull();
  });

  it('takes an accessible name when labelled', () => {
    render(<BrandMark size={40} label="Aura" />);
    const img = screen.getByRole('img', { name: 'Aura' });
    expect(img.getAttribute('aria-hidden')).toBeNull();
  });

  it('paints with the current text colour', () => {
    expect(drawn(40).getAttribute('fill')).toBe('currentColor');
  });
});
