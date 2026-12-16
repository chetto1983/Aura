import { useEffect, useRef } from 'react';
import { Globe } from 'lucide-react';
import { useTranslation } from 'react-i18next';
import { useSidePanelBrowser } from '../../shell/sidePanelContext';
import type { TurnBrowser } from './liveBrowserSession';
import { Button } from '@/components/ui/button';

// What the latest turn shows of its browser. The live view itself belongs to the panel beside the
// chat: the card never mounts it, so only one viewer ever holds the session.
export function BrowserTurnCard({
  browser,
  conversationId,
}: {
  readonly browser: TurnBrowser;
  readonly conversationId: string;
}) {
  const { t } = useTranslation();
  const slot = useSidePanelBrowser();
  const { session, turnStart, site, step } = browser;
  const autoOpenBrowser = slot?.autoOpenBrowser;
  // A session already there when the card mounts comes from a conversation loaded from history:
  // only one that appears while the page is live opens the panel.
  const mountedSession = useRef(session);
  // Once per turn and session: the panel's own once-key set holds a close for the rest of the turn.
  useEffect(() => {
    if (session !== null && session !== mountedSession.current)
      autoOpenBrowser?.(session, `${conversationId}:${String(turnStart)}:${session}`);
  }, [autoOpenBrowser, conversationId, session, turnStart]);
  const ended = session === null && step?.running !== true;

  return (
    <section
      aria-label={t('browserLive.card.label')}
      className="flex items-center gap-3 rounded-lg border border-border bg-surface px-3 py-2"
    >
      <Globe aria-hidden="true" className="size-4 shrink-0 text-text-muted" />
      <span className="flex min-w-0 flex-1 flex-col">
        <span className="truncate text-sm text-text">{site || session}</span>
        {step === null ? null : (
          <span className="truncate text-xs text-text-muted">
            {step.summary === '' ? step.verb : `${step.verb} · ${step.summary}`}
          </span>
        )}
      </span>
      {ended ? (
        <span className="shrink-0 text-xs text-text-muted">{t('browserLive.card.ended')}</span>
      ) : null}
      {session === null ? null : slot === null ? (
        <Button asChild variant="outline" size="sm">
          <a href={`/browser/${encodeURIComponent(session)}`} target="_blank" rel="noopener">
            {t('browserLive.card.open')}
          </a>
        </Button>
      ) : (
        <Button
          type="button"
          variant="outline"
          size="sm"
          disabled={slot.shownSession === session}
          onClick={() => {
            slot.openBrowser(session);
          }}
        >
          {t(slot.shownSession === session ? 'browserLive.card.shown' : 'browserLive.card.open')}
        </Button>
      )}
    </section>
  );
}
