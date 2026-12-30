import { useEffect, useRef } from 'react';
import { useTranslation } from 'react-i18next';
import { useAuiState } from '@assistant-ui/react';
import type { MoreHistory } from './useHistoryParts';
import { THREAD_ATTRIBUTE } from './useHeldCard';
import { Button } from '@/components/ui/button';

/** The side of a chat that goes on past what is on screen: it brings the next part as the reader
 *  nears it. The row is as tall idle as loading, so that nothing on screen moves. */
export function MoreMessages({
  side,
  there,
  loading,
  failed,
  load,
}: MoreHistory & { readonly side: 'earlier' | 'later' }) {
  const { t } = useTranslation();
  const row = useRef<HTMLDivElement>(null);
  const drawn = useAuiState((s) => s.thread.messages.length);
  const waits = there && !loading && !failed;

  useEffect(() => {
    const viewport = row.current?.closest(`[${THREAD_ATTRIBUTE}]`);
    if (!viewport || !waits || drawn === 0) return undefined;
    const look = () => {
      const { scrollTop, clientHeight, scrollHeight } = viewport;
      const left = side === 'earlier' ? scrollTop : scrollHeight - clientHeight - scrollTop;
      if (left < clientHeight) load();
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
  }, [side, waits, drawn, load]);

  if (!there) return null;
  return (
    <div ref={row} className="grid min-h-[44px] place-items-center text-sm text-text-muted">
      {loading ? <p role="status">{t(`chat.${side}.loading`)}</p> : null}
      {failed ? (
        <Button
          type="button"
          variant="outline"
          onClick={load}
          className="h-auto min-h-[44px] max-w-full whitespace-normal"
        >
          {t(`chat.${side}.retry`)}
        </Button>
      ) : null}
    </div>
  );
}
