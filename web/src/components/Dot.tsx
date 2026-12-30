import { cn } from '@/lib/utils';

/** The one dot of the cockpit: something is there to look at. What, the caller's words say. */
export function Dot({
  testId,
  className,
}: {
  readonly testId?: string;
  readonly className?: string;
}) {
  return (
    <span
      aria-hidden="true"
      data-testid={testId}
      className={cn('size-[8px] shrink-0 rounded-full bg-accent-text', className)}
    />
  );
}
