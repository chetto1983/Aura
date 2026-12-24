import { useCallback, useEffect, useLayoutEffect, useRef, type ReactNode } from 'react';
import { useTranslation } from 'react-i18next';
import { useBlocker, type BlockerFunction } from 'react-router';
import { stateKeys } from './areaPages';
import { ConfirmDialog } from '@/components/ui/confirm-dialog';

/**
 * The question before unsaved text of a page of an area is lost, to be rendered by the page. It asks
 * before the history leaves the page (a row, the arrow, Back, another page of the cockpit), and has
 * the browser ask before the tab is closed or reloaded. Android's Back on the open question is
 * "stay", as on every Dialog.
 */
export function useUnsavedGuard(
  dirty: boolean,
  save: {
    readonly isPending: boolean;
    readonly isError: boolean;
    /** Something was typed after the save on its way was sent. */
    readonly unsent: boolean;
  },
  /** The id of the field to go to after "stay", instead of where the person was. */
  stayOn?: string,
  /** Given once the page is finished with (saved, added, discarded): what leaves it. It is not
   * called when the question was open, which already takes the person where they asked to go. */
  finished?: () => void,
): ReactNode {
  const { t } = useTranslation();
  const blocker = useBlocker(
    useCallback<BlockerFunction>(
      ({ currentLocation, nextLocation }) => {
        const here = stateKeys(currentLocation.state);
        const there = stateKeys(nextLocation.state);
        // An address alone may change under the page, as a conversation gets its own.
        return dirty && (here.surface !== there.surface || here.page !== there.page);
      },
      [dirty],
    ),
  );

  // Where the person was when asked, for "stay" to put them back: the dialog has no trigger to
  // give the focus to. Leaving, the page they reach takes it.
  const asking = blocker.state === 'blocked';
  const askedFrom = useRef<Element | null>(null);
  const stayedAt = useRef<Element | null>(null);
  useLayoutEffect(() => {
    if (asking) askedFrom.current = document.activeElement;
  }, [asking]);

  // While a save is on its way the text is not lost yet, and after one that failed it says so.
  // With nothing unsaved the question is on its way out, and keeps the words of the save it waited
  // for: it must not turn into "you lose them" for a frame.
  const [title, body, leave] =
    save.isPending || !dirty
      ? ['savingTitle', save.unsent ? 'savingMoreBody' : 'savingBody', 'leaveSaving']
      : ['title', save.isError ? 'failedBody' : 'body', 'leave'];

  // A save that was on its way can answer while the question is open: nothing is lost any more.
  const proceeded = useRef(false);
  useEffect(() => {
    if (blocker.state !== 'blocked' || dirty) return;
    proceeded.current = true;
    blocker.proceed();
  }, [blocker, dirty]);

  // After the render that lets the question go, so leaving is not asked about.
  const done = finished !== undefined;
  useEffect(() => {
    if (done && !proceeded.current) finished();
    // eslint-disable-next-line react-hooks/exhaustive-deps -- leaves once, when done
  }, [done]);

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
      open={asking}
      onOpenChange={(open) => {
        if (open || blocker.state !== 'blocked') return;
        stayedAt.current = askedFrom.current;
        blocker.reset();
      }}
      onCloseAutoFocus={(event) => {
        const asked = stayedAt.current;
        stayedAt.current = null;
        if (asked === null) return;
        const back = (stayOn === undefined ? null : document.getElementById(stayOn)) ?? asked;
        if (!(back instanceof HTMLElement) || !back.isConnected) return;
        event.preventDefault();
        back.focus();
      }}
      title={t(`settings.unsaved.${title}`)}
      description={t(`settings.unsaved.${body}`)}
      cancelLabel={t('settings.unsaved.stay')}
      confirmLabel={t(`settings.unsaved.${leave}`)}
      onConfirm={() => {
        if (blocker.state === 'blocked') blocker.proceed();
      }}
    />
  );
}
