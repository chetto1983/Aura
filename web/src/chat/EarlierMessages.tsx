import { useEffect, useRef } from 'react';
import { useTranslation } from 'react-i18next';
import { useAuiState } from '@assistant-ui/react';
import type { EarlierHistory } from './useEarlierHistory';
import { THREAD_ATTRIBUTE } from './useHeldCard';
import { Button } from '@/components/ui/button';

/** The top of a chat that goes on above: it brings the part before as the reader nears it. The row
 *  is as tall idle as loading, so that nothing on screen moves. */
export function EarlierMessages({ earlier, loading, failed, load }: EarlierHistory) {
  const { t } = useTranslation();
  const row = useRef<HTMLDivElement>(null);
  const drawn = useAuiState((s) => s.thread.messages.length);
  const waits = earlier && !loading && !failed;

  useEffect(() => {
    const viewport = row.current?.closest(`[${THREAD_ATTRIBUTE}]`);
    if (!viewport || !waits || drawn === 0) return undefined;
    const look = () => {
      if (viewport.scrollTop < viewport.clientHeight) load();
    };
    viewport.addEventListener('scroll', look, { passive: true });
    // A part can be shorter than the screen. The second frame: the thread jumps to where it opens
    // in the first.
    let frame = requestAnimationFrame(() => {
      frame = requestAnimationFrame(look);
    });
    return () => {
      cancelAnimationFrame(frame);
      viewport.removeEventListener('scroll', look);
    };
  }, [waits, drawn, load]);

  if (!earlier) return null;
  return (
    <div ref={row} className="grid min-h-[44px] place-items-center text-sm text-text-muted">
      {loading ? <p role="status">{t('chat.earlier.loading')}</p> : null}
      {failed ? (
        <Button
          type="button"
          variant="outline"
          onClick={load}
          className="h-auto min-h-[44px] max-w-full whitespace-normal"
        >
          {t('chat.earlier.retry')}
        </Button>
      ) : null}
    </div>
  );
}
