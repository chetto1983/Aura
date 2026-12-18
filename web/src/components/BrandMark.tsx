import { cn } from '@/lib/utils';

// The Ponte mark, copied from public/brand/aura-mark.svg and aura-mark-16.svg (the masters, built
// by VectorCraft from public/brand/src). At 16 px and below the 16-pixel cut keeps every horizontal
// edge on a whole pixel; the master's slot would blur there.
const MASTER =
  '16,219 128,25.01 240,219 192.002,219 169.48,180 104.99,180 120.001,154 154.47,154 137.236,124.149 147.38,106.58 138.14,90.58 63.998,219';
const SMALL =
  '0,15 8,1.14 16,15 12.502,15 10.77,12 6.68,12 7.834,10 9.61,10 8.722,8.46 9.61,6.92 8.88,5.67 3.498,15';

export interface BrandMarkProps {
  readonly size: number;
  /** The accessible name. Leave it out where visible text beside the mark already says "Aura". */
  readonly label?: string;
  readonly className?: string;
}

export function BrandMark({ size, label, className }: BrandMarkProps) {
  const small = size <= 16;
  const points = small ? SMALL : MASTER;
  return (
    <svg
      viewBox={small ? '0 0 16 16' : '0 0 256 256'}
      width={size}
      height={size}
      fill="currentColor"
      role={label === undefined ? undefined : 'img'}
      aria-label={label}
      aria-hidden={label === undefined ? true : undefined}
      focusable="false"
      className={cn('shrink-0', className)}
    >
      <polygon points={points} />
    </svg>
  );
}
