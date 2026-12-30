import type { ReactNode } from 'react';
import { ChevronLeft, ChevronRight } from 'lucide-react';
import { useTranslation } from 'react-i18next';
import { ariaKeys } from '@/lib/shortcuts';
import { cn } from '@/lib/utils';

/** The list a document was opened from, and the place in it when it is known ("1 di 4"). */
export interface ListPlaceWords {
  readonly name: string;
  readonly place: string;
}

const PRESSABLE =
  'rounded-lg outline-none focus-visible:ring-2 focus-visible:ring-ring disabled:opacity-40';

const wordsOf = ({ name, place }: ListPlaceWords) => [name, place].filter(Boolean).join(' · ');

/** The previous and the next document, for one that does not wait to be checked. */
export function StepArrows({
  onStep,
  can,
}: {
  readonly onStep: (to: 'previous' | 'next') => void;
  readonly can: (to: 'previous' | 'next') => boolean;
}) {
  const { t } = useTranslation();
  return (['previous', 'next'] as const).map((to) => {
    const Icon = to === 'previous' ? ChevronLeft : ChevronRight;
    return (
      <button
        key={to}
        type="button"
        aria-label={t(`documents.detail.${to}`)}
        aria-keyshortcuts={ariaKeys('documents.detail', to)}
        disabled={!can(to)}
        onClick={() => {
          onStep(to);
        }}
        className={cn(
          PRESSABLE,
          'grid h-[44px] w-[44px] shrink-0 place-items-center text-accent-text hover:bg-surface-2 md:h-9 md:w-9',
        )}
      >
        <Icon aria-hidden="true" className="size-5" />
      </button>
    );
  });
}

/** The first line of the column on a computer: the way back to the list, by its name. */
export function WayBack({
  list,
  onBack,
  children,
}: {
  readonly list: ListPlaceWords;
  readonly onBack: () => void;
  readonly children?: ReactNode;
}) {
  return (
    <div className="flex items-center gap-1">
      <button
        type="button"
        onClick={onBack}
        aria-keyshortcuts={ariaKeys('documents.detail', 'back')}
        className={cn(
          PRESSABLE,
          '-ml-1 flex min-h-[44px] min-w-0 flex-1 items-center gap-1.5 text-left text-sm font-semibold! text-accent-text md:min-h-9',
        )}
      >
        <ChevronLeft aria-hidden="true" className="size-5 shrink-0" />
        <span className="truncate">{wordsOf(list)}</span>
      </button>
      {children}
    </div>
  );
}

/** The phone's one bar on an open document: back, the place in the list, and "…". */
export function DetailPhoneBar({
  list,
  onBack,
  steps,
  more,
}: {
  readonly list: ListPlaceWords;
  readonly onBack: () => void;
  readonly steps?: ReactNode;
  readonly more?: ReactNode;
}) {
  return (
    <header className="relative flex h-[calc(3.375rem+env(safe-area-inset-top))] shrink-0 items-center border-b border-border bg-surface px-1 pt-[env(safe-area-inset-top)]">
      <button
        type="button"
        aria-label={wordsOf(list)}
        onClick={onBack}
        className={cn(PRESSABLE, 'grid size-12 place-items-center')}
      >
        <ChevronLeft aria-hidden="true" className="size-6" />
      </button>
      <p
        // In the middle of the screen whatever stands at the two ends.
        className="pointer-events-none absolute inset-x-24 bottom-0 grid h-[3.375rem] place-items-center text-[0.95rem] font-semibold"
      >
        <span className="max-w-full truncate">{list.place || list.name}</span>
      </p>
      <span className="ml-auto flex items-center">
        {steps}
        {more}
      </span>
    </header>
  );
}
