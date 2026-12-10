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

  it('draws no sweep unless asked', () => {
    const svg = drawn(16);
    expect(svg.querySelector('clipPath')).toBeNull();
    expect(svg.querySelector('.aura-mark-sweep')).toBeNull();
  });

  it('sweeps a gradient band clipped by the mark itself', () => {
    const { container } = render(<BrandMark size={16} sweep />);
    const svg = container.querySelector('svg');
    if (svg === null) throw new Error('no svg rendered');
    const clip = svg.querySelector('clipPath');
    const band = svg.querySelector('linearGradient');
    const rect = svg.querySelector('rect.aura-mark-sweep');
    expect(clip?.querySelector('polygon')?.getAttribute('points')).toMatch(/^0,15 8,1.14 16,15/);
    // The clip sits on the group, not the moving rect: on the rect it would travel with it.
    if (clip === null || band === null || rect === null) throw new Error('no sweep rendered');
    expect(rect.parentElement?.getAttribute('clip-path')).toBe(`url(#${clip.id})`);
    expect(rect.getAttribute('fill')).toBe(`url(#${band.id})`);
  });

  it('gives each sweeping mark its own definitions', () => {
    const { container } = render(
      <>
        <BrandMark size={16} sweep />
        <BrandMark size={16} sweep />
      </>,
    );
    const ids = [...container.querySelectorAll('clipPath, linearGradient')].map((n) => n.id);
    expect(new Set(ids).size).toBe(4);
    for (const id of ids) expect(id).toMatch(/^[A-Za-z0-9_-]+$/);
  });
});
