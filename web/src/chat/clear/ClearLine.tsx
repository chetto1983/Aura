import { useEffect, useRef } from 'react';
import { useTranslation } from 'react-i18next';

export interface ClearLineProps {
  /** Scroll the line into view: it answers the command this page has just run. */
  readonly reveal: boolean;
}

/** Where Aura started afresh: she reads nothing above it. */
export function ClearLine({ reveal }: ClearLineProps) {
  const { t } = useTranslation();
  const line = useRef<HTMLDivElement>(null);
  useEffect(() => {
    if (reveal) line.current?.scrollIntoView({ block: 'nearest' });
  }, [reveal]);
  return (
    <div ref={line} data-clear-line className="my-2 flex items-center gap-3">
      <span aria-hidden="true" className="h-px flex-1 bg-border" />
      <p className="max-w-[80%] text-center text-[0.75rem] text-text-muted">
        {t('chat.clear.line')}
      </p>
      <span aria-hidden="true" className="h-px flex-1 bg-border" />
    </div>
  );
}
