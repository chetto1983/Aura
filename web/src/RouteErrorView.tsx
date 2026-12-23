import { useEffect, type ReactNode } from 'react';
import { useRouteError } from 'react-router';
import i18n from './i18n/i18n';
import { isStaleChunkError, reloadOnce } from './staleChunk';
import { Button } from '@/components/ui/button';

/** The page shown in place of a broken one. It needs no provider, so any boundary can use it. */
export function ErrorPage({ title, hint }: { readonly title: string; readonly hint?: string }) {
  return (
    <div role="alert" className="grid h-dvh place-items-center bg-bg px-6 text-center text-text">
      <div className="max-w-md">
        <p className="text-sm font-medium text-text">{title}</p>
        {hint === undefined ? null : <p className="mt-2 text-xs text-text-muted">{hint}</p>}
        <Button
          type="button"
          className="mt-4"
          onClick={() => {
            window.location.reload();
          }}
        >
          {i18n.t('errorBoundary.reload')}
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
