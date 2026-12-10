import { useState } from 'react';
import { useTranslation } from 'react-i18next';
import { formatElapsed } from './durationFormat';
import { BrandMark } from '@/components/BrandMark';
import { useNow } from '@/lib/useNow';

/**
 * The row above the composer while a run is live (brand-ponte spec, §The working line). The
 * seconds count from this row's mount, not from the run's start, and stay out of the live
 * region: announced, they would interrupt every second.
 */
export function WorkingLine() {
  const { i18n, t } = useTranslation();
  const [startedAt] = useState(() => Date.now());
  const now = useNow(1000);
  const wholeSeconds = Math.floor((now - startedAt) / 1000) * 1000;
  return (
    <div
      role="status"
      className="flex items-center gap-2 px-3 py-1 text-[0.75rem] text-text-muted sm:px-4"
    >
      <BrandMark size={16} sweep className="text-text-faint" />
      <span className="aura-thinking-shimmer">{t('chat.running')}</span>
      <span
        aria-hidden="true"
        data-testid="working-line-elapsed"
        className="text-text-faint tabular-nums"
      >
        {formatElapsed(wholeSeconds, i18n.resolvedLanguage ?? i18n.language, t)}
      </span>
    </div>
  );
}
