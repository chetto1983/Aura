import { useCallback, useEffect, useLayoutEffect, type ReactNode } from 'react';
import { useTranslation } from 'react-i18next';
import { useBlocker, type BlockerFunction } from 'react-router';
import { stateKeys } from '../shell/useRoutedSurface';
import { ConfirmDialog } from '@/components/ui/confirm-dialog';

/**
 * The question before unsaved text of a settings page is lost, to be rendered by the page. It asks
 * before the history leaves the page (a row, the arrow, Back, another page of the cockpit), and has
 * the browser ask before the tab is closed or reloaded. Android's Back on the open question is
 * "stay", as on every Dialog.
 */
export function useUnsavedGuard(dirty: boolean): ReactNode {
  const { t } = useTranslation();
  const blocker = useBlocker(
    useCallback<BlockerFunction>(
      ({ currentLocation, nextLocation }) => {
        const here = stateKeys(currentLocation.state);
        const there = stateKeys(nextLocation.state);
        // An address alone may change under the page, as a conversation gets its own.
        return dirty && (here.surface !== there.surface || here.settings !== there.settings);
      },
      [dirty],
    ),
  );

  // A save that was on its way can answer while the question is open: nothing is lost any more.
  useEffect(() => {
    if (blocker.state === 'blocked' && !dirty) blocker.proceed();
  }, [blocker, dirty]);

  // A layout effect, so that the tab is let go in the same commit as the save that answered.
  useLayoutEffect(() => {
    if (!dirty) return undefined;
    const hold = (event: BeforeUnloadEvent) => {
      event.preventDefault();
    };
    window.addEventListener('beforeunload', hold);
    return () => {
      window.removeEventListener('beforeunload', hold);
    };
  }, [dirty]);

  return (
    <ConfirmDialog
      open={blocker.state === 'blocked'}
      onOpenChange={(open) => {
        if (!open && blocker.state === 'blocked') blocker.reset();
      }}
      title={t('settings.unsaved.title')}
      description={t('settings.unsaved.body')}
      cancelLabel={t('settings.unsaved.stay')}
      confirmLabel={t('settings.unsaved.leave')}
      onConfirm={() => {
        if (blocker.state === 'blocked') blocker.proceed();
      }}
    />
  );
}
