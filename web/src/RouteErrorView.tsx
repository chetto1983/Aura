import { useEffect, type ReactNode } from 'react';
import { useRouteError } from 'react-router';
import i18n from './i18n/i18n';
import { isStaleChunkError, reloadOnce } from './staleChunk';
import { Button } from '@/components/ui/button';

/** The page shown in place of another. It needs no provider, so any boundary can use it. It offers
 *  a reload unless the caller has a lighter way to try again. A `quiet` page is a state being
 *  waited out: its title is announced politely and nothing else of it. */
export function ErrorPage({
  title,
  hint,
  quiet = false,
  action,
}: {
  readonly title: string;
  readonly hint?: string;
  readonly quiet?: boolean;
  readonly action?: { readonly label: string; readonly run: () => void; readonly busy?: boolean };
}) {
  return (
    <div
      role={quiet ? undefined : 'alert'}
      className="grid h-dvh place-items-center bg-bg px-6 text-center text-text"
    >
      <div className="max-w-md">
        <p role={quiet ? 'status' : undefined} className="text-sm font-medium text-text">
          {title}
        </p>
        {hint === undefined ? null : <p className="mt-2 text-xs text-text-muted">{hint}</p>}
        <Button
          type="button"
          className="mt-4"
          disabled={action?.busy === true}
          onClick={() => {
            if (action === undefined) window.location.reload();
            else action.run();
          }}
        >
          {action?.label ?? i18n.t('errorBoundary.reload')}
        </Button>
      </div>
    </div>
  );
}

export function RouteErrorView(): ReactNode {
  const error = useRouteError();
  // A chunk that fails offline was lost with the connection: nothing says Aura changed.
  const stale = isStaleChunkError(error) && navigator.onLine;
  useEffect(() => {
    if (stale) reloadOnce();
  }, [stale]);
  return stale ? (
    <ErrorPage title={i18n.t('errorBoundary.updated')} />
  ) : (
    <ErrorPage title={i18n.t('errorBoundary.title')} hint={i18n.t('errorBoundary.action')} />
  );
}
