import { ChevronDown, ChevronRight } from 'lucide-react';
import { Button } from '@/components/ui/button';

/** A section's plain heading. A click folds its rows; the arrow shows on hover and focus. */
export function ListHeading({
  label,
  folded,
  onToggle,
}: {
  readonly label: string;
  readonly folded: boolean;
  readonly onToggle: () => void;
}) {
  const Arrow = folded ? ChevronRight : ChevronDown;
  return (
    <h2 className="flex min-w-0">
      <Button
        type="button"
        variant="ghost"
        aria-expanded={!folded}
        onClick={onToggle}
        className="group h-[44px] min-h-[44px] justify-start gap-1 px-2 text-[0.8125rem] font-semibold text-text-faint hover:bg-transparent hover:text-text"
      >
        {label}
        <Arrow
          aria-hidden="true"
          className="size-3.5 opacity-0 group-hover:opacity-100 group-focus-visible:opacity-100"
        />
      </Button>
    </h2>
  );
}
