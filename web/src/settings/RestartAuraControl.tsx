import { useEffect, useRef, useState } from 'react';
import { Loader2, RotateCw } from 'lucide-react';
import { useTranslation } from 'react-i18next';
import { Spinner } from '../components/Spinner';
import { browserRestartDeps, requestRestart, watchRestart } from './restartAura';
import { PressRow } from './SettingsRows';
import { Button } from '@/components/ui/button';
import { ConfirmDialog } from '@/components/ui/confirm-dialog';
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog';
import { cn } from '@/lib/utils';

type RestartStatus = 'idle' | 'restarting' | 'timedOut' | 'unsupported' | 'failed';

interface RestartAuraControlProps {
  /** Drawn as a row of a settings card, rather than as a button. */
  readonly row?: boolean;
  /** The first run restarts on the press: it has just said why. */
  readonly ask?: boolean;
  /** Aura is back and the page was kept: what it showed as waiting may not wait any more. */
  readonly onStayed?: (() => void) | undefined;
}

// RestartAuraControl carries out the restart for an operator with no shell on the box. Once the
// daemon accepts, the page is blocked: every other control would be talking to a process that is
// about to exit.
export function RestartAuraControl({ row = false, ask = true, onStayed }: RestartAuraControlProps) {
  const { t } = useTranslation();
  const [asking, setAsking] = useState(false);
  const root = useRef<HTMLDivElement>(null);
  const sent = useRef(false);
  const [status, setStatus] = useState<RestartStatus>('idle');
  const [pending, setPending] = useState(false);
  const [failure, setFailure] = useState('');
  // A ref, so that a new callback does not start the watch again.
  const stayed = useRef(onStayed);
  const watched = onStayed !== undefined;
  useEffect(() => {
    stayed.current = onStayed;
  }, [onStayed]);

  useEffect(() => {
    if (status !== 'restarting') return undefined;
    return watchRestart(
      browserRestartDeps,
      () => {
        setStatus('timedOut');
      },
      // With no one to tell, nothing on the page can keep it: it waits for the reload.
      watched
        ? () => {
            setStatus('idle');
            stayed.current?.();
          }
        : undefined,
    );
  }, [status, watched]);

  async function restart() {
    // A ref: two presses can arrive before the state is drawn.
    if (sent.current) return;
    sent.current = true;
    setPending(true);
    try {
      const outcome = await requestRestart();
      setStatus(outcome === 'accepted' ? 'restarting' : 'unsupported');
    } catch (err) {
      setFailure(err instanceof Error ? err.message : String(err));
      setStatus('failed');
    } finally {
      sent.current = false;
      setPending(false);
    }
  }

  const timedOut = status === 'timedOut';

  function press() {
    if (ask) setAsking(true);
    else void restart();
  }

  return (
    <div ref={root} className={row ? 'flex flex-col' : 'mt-3 flex flex-col items-start gap-2'}>
      {row ? (
        <PressRow label={t('settings.restart.action')} busy={pending} onPress={press} />
      ) : (
        <Button
          type="button"
          variant="outline"
          disabled={pending}
          aria-busy={pending}
          onClick={press}
          className={ask ? 'min-h-[44px]' : undefined}
        >
          {pending ? <Spinner /> : <RotateCw aria-hidden="true" />}
          {t('settings.restart.action')}
        </Button>
      )}
      <ConfirmDialog
        open={asking}
        onOpenChange={setAsking}
        onCloseAutoFocus={(event) => {
          event.preventDefault();
          root.current?.querySelector('button')?.focus();
        }}
        title={t('settings.restart.action')}
        description={t('settings.restart.question')}
        cancelLabel={t('settings.restart.cancel')}
        confirmLabel={t('settings.restart.confirm')}
        confirmVariant="default"
        onConfirm={() => {
          setAsking(false);
          void restart();
        }}
      />
      {status === 'unsupported' ? (
        <p role="alert" className={cn('text-danger', row && 'px-4 pb-3')}>
          {t('settings.restart.unsupported')}
        </p>
      ) : null}
      {status === 'failed' ? (
        <p role="alert" className={cn('text-danger', row && 'px-4 pb-3')}>
          {t('settings.restart.failed', { message: failure })}
        </p>
      ) : null}

      <Dialog
        open={status === 'restarting' || timedOut}
        // Escape is refused below until the restart times out; Back arrives here, so it is too.
        onOpenChange={(open) => {
          if (!open && timedOut) setStatus('idle');
        }}
      >
        <DialogContent
          role="alertdialog"
          aria-modal="true"
          showCloseButton={false}
          onEscapeKeyDown={(event) => {
            if (!timedOut) event.preventDefault();
          }}
          onInteractOutside={(event) => {
            event.preventDefault();
          }}
          className="w-[calc(100vw-2rem)] max-w-sm items-center py-8 text-center"
        >
          <DialogHeader aria-live="assertive" className="items-center gap-3 text-center">
            {timedOut ? null : (
              <Loader2 aria-hidden="true" className="size-8 animate-spin text-text-muted" />
            )}
            <DialogTitle>
              {timedOut ? t('settings.restart.timedOutTitle') : t('settings.restart.restarting')}
            </DialogTitle>
            <DialogDescription>
              {timedOut ? t('settings.restart.timedOutBody') : t('settings.restart.restartingBody')}
            </DialogDescription>
          </DialogHeader>
          {timedOut ? (
            <DialogFooter className="w-full justify-center">
              <Button
                type="button"
                variant="outline"
                onClick={() => {
                  setStatus('idle');
                }}
              >
                {t('settings.restart.close')}
              </Button>
              <Button
                type="button"
                disabled={pending}
                aria-busy={pending}
                onClick={() => void restart()}
              >
                {pending ? <Spinner /> : null}
                {t('settings.restart.tryAgain')}
              </Button>
            </DialogFooter>
          ) : null}
        </DialogContent>
      </Dialog>
    </div>
  );
}
