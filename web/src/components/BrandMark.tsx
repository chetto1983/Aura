import { useId } from 'react';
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
  /** Draw the working state: a band of `accent-text` crossing the mark (motion.css). */
  readonly sweep?: boolean;
}

const BAND_STOPS = [
  { offset: 0.41, opacity: 0 },
  { offset: 0.5, opacity: 1 },
  { offset: 0.59, opacity: 0 },
] as const;

// The band runs at 120°, parallel to the slot, like the CSS gradient of the prototype. The rect is
// three viewBoxes square, so its bounding box keeps the angle; these ends are 120° through the
// centre of that box, at the length a CSS gradient would take.
function Sweep({ points }: { readonly points: string }) {
  // useId's characters are not all safe in url(#…) across React versions: keep the safe ones.
  const id = useId().replace(/[^A-Za-z0-9_-]/g, '');
  const clip = `aura-mark-clip-${id}`;
  const band = `aura-mark-band-${id}`;
  return (
    <>
      <defs>
        <clipPath id={clip}>
          <polygon points={points} />
        </clipPath>
        <linearGradient id={band} x1="-0.0915" y1="0.1585" x2="1.0915" y2="0.8415">
          {BAND_STOPS.map(({ offset, opacity }) => (
            <stop
              key={offset}
              offset={offset}
              style={{ stopColor: 'var(--color-accent-text)', stopOpacity: opacity }}
            />
          ))}
        </linearGradient>
      </defs>
      {/* The clip sits on the group: on the moving rect it would travel with the band. */}
      <g clipPath={`url(#${clip})`}>
        <rect
          className="aura-mark-sweep"
          x="-100%"
          y="-100%"
          width="300%"
          height="300%"
          fill={`url(#${band})`}
        />
      </g>
    </>
  );
}

export function BrandMark({ size, label, className, sweep = false }: BrandMarkProps) {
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
      {sweep ? <Sweep points={points} /> : null}
    </svg>
  );
}
