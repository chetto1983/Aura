import { ChevronLeft, ChevronRight } from 'lucide-react';
import { useTranslation } from 'react-i18next';
import { Button } from '@/components/ui/button';

/** "v2 of 3" between a previous and a next button; `index` is zero-based. */
export function ArtifactVersionStepper({
  index,
  count,
  onStep,
}: {
  readonly index: number;
  readonly count: number;
  readonly onStep: (delta: -1 | 1) => void;
}) {
  const { t } = useTranslation();
  const previous = t('artifacts.workspace.versionPrevious');
  const next = t('artifacts.workspace.versionNext');
  return (
    <span className="flex shrink-0 items-center">
      <Button
        variant="ghost"
        size="icon"
        data-version-step="previous"
        disabled={index <= 0}
        onClick={() => {
          onStep(-1);
        }}
        aria-label={previous}
        title={previous}
      >
        <ChevronLeft />
      </Button>
      <span className="px-1 text-xs tabular-nums text-text-muted">
        {t('artifacts.workspace.versionOf', { current: index + 1, total: count })}
      </span>
      <Button
        variant="ghost"
        size="icon"
        data-version-step="next"
        disabled={index >= count - 1}
        onClick={() => {
          onStep(1);
        }}
        aria-label={next}
        title={next}
      >
        <ChevronRight />
      </Button>
    </span>
  );
}
