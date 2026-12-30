import { useId, type ReactNode } from 'react';
import { cn } from '@/lib/utils';

/** One field: its name over its control, or at its left on a phone, and what else was found. */
export function Field({
  legend,
  under = [],
  underLabel,
  children,
}: {
  readonly legend: string;
  readonly under?: readonly ReactNode[];
  readonly underLabel?: string;
  readonly children: ReactNode;
}) {
  const labelId = useId();
  return (
    <div className="min-w-0">
      <div className="grid min-h-[48px] grid-cols-[7.25rem_minmax(0,1fr)] items-center gap-2.5 border-b border-border md:block md:min-h-0 md:border-0">
        <span className="min-w-0 text-sm break-words text-text-faint md:mb-1 md:block">
          {legend}
        </span>
        {children}
      </div>
      {under.length > 0 && (
        <div
          role="group"
          {...(underLabel === undefined ? {} : { 'aria-labelledby': labelId })}
          className={cn('flex flex-wrap items-center gap-2 py-2 md:pt-1.5 md:pb-0')}
        >
          {underLabel !== undefined && (
            <span id={labelId} className="text-sm text-text-faint">
              {underLabel}
            </span>
          )}
          {under}
        </div>
      )}
    </div>
  );
}
