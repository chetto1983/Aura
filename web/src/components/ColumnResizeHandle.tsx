import type { ColumnResizeControl } from './useColumnResize';
import { cn } from '@/lib/utils';

// The drag handle for a useColumnResize column. It is a <button> carrying role="separator" —
// the WAI-ARIA window-splitter pattern wants a FOCUSABLE separator, and starting from a
// natively-focusable element is what keeps the keyboard contract from rotting into an
// unreachable div. Drag it, or focus it and use the arrow keys (Shift for a bigger step,
// Home/End for the bounds). It is `lg`-only: below that breakpoint neither column exists.
export interface ColumnResizeHandleProps {
  readonly resize: ColumnResizeControl;
  readonly label: string;
  readonly className?: string;
}

// The lint rule below has no model for the splitter pattern and reads "separator" as decorative.
/* eslint-disable jsx-a11y/no-interactive-element-to-noninteractive-role */
export function ColumnResizeHandle({ resize, label, className }: ColumnResizeHandleProps) {
  const isVertical = resize.axis === 'vertical';
  return (
    <button
      type="button"
      role="separator"
      aria-orientation={isVertical ? 'horizontal' : 'vertical'}
      aria-label={label}
      aria-valuenow={resize.size}
      aria-valuemin={resize.min}
      aria-valuemax={resize.max}
      onPointerDown={resize.onPointerDown}
      onKeyDown={resize.onKeyDown}
      className={cn(
        'relative z-10 hidden lg:block lg:shrink-0 lg:bg-border lg:outline-none lg:ring-inset',
        isVertical
          ? 'lg:h-px lg:cursor-row-resize after:absolute after:inset-x-0 after:top-1/2 after:h-3 after:-translate-y-1/2 after:content-[""]'
          : 'lg:w-px lg:cursor-col-resize after:absolute after:inset-y-0 after:left-1/2 after:w-3 after:-translate-x-1/2 after:content-[""]',
        'hover:lg:bg-border-strong focus-visible:lg:ring-2 focus-visible:lg:ring-ring',
        className,
      )}
    />
  );
}
/* eslint-enable jsx-a11y/no-interactive-element-to-noninteractive-role */
