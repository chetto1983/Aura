import { useId, useRef, useState } from 'react';
import { useQueryClient } from '@tanstack/react-query';
import { useTranslation } from 'react-i18next';
import { ShieldCheck } from 'lucide-react';
import { useCapabilities } from '../admin/useAdmin';
import { PasswordChangeForm } from '../auth/PasswordChangeForm';
import { goToSignIn } from '../auth/passwordChangeApi';
import { BackupCodes } from './BackupCodes';
import { TotpSetup } from './TotpSetup';
import { disableTotp, enableTotp, regenerateBackupCodes, type TotpEnrollment } from './securityApi';
import { Alert, AlertDescription } from '@/components/ui/alert';
import { Badge } from '@/components/ui/badge';
import { Button } from '@/components/ui/button';
import { ConfirmDialog } from '@/components/ui/confirm-dialog';

/** The «Sicurezza» Settings pane: every identity's own sign-in security. */
export function SecurityPanel() {
  const { t } = useTranslation();
  const headingId = useId();
  return (
    <section aria-labelledby={headingId} className="flex flex-col gap-4">
      <h2 id={headingId} className="flex items-center gap-2 text-[20px] font-semibold text-text">
        <ShieldCheck aria-hidden="true" className="size-5 text-accent-text" />
        {t('settings.security.heading')}
      </h2>
      <TwoStepSignIn />
      <PasswordChange />
    </section>
  );
}

// A change ends every session of the account, this one included, so its end is the sign-in page.
function PasswordChange() {
  const { t } = useTranslation();
  const headingId = useId();
  return (
    <section
      aria-labelledby={headingId}
      className="flex flex-col gap-4 rounded-md border border-border bg-surface px-4 py-4"
    >
      <div className="flex flex-col gap-1">
        <h3 id={headingId} className="text-[15.5px] font-semibold text-text">
          {t('settings.security.password.title')}
        </h3>
        <p className="text-[13px] text-text-muted">
          {t('settings.security.password.description')}
        </p>
      </div>
      <PasswordChangeForm onDone={goToSignIn} />
    </section>
  );
}

type Action = 'enable' | 'regenerate' | 'disable';

// The phases are LibreChat's (off → QR, key and codes → first code → on; on → new codes or off).
// The key and the codes live only in this component's state, so leaving the section forgets them;
// TOTP stays off until Authula accepts the first code, and the next "turn on" starts over.
function TwoStepSignIn() {
  const { t } = useTranslation();
  const queryClient = useQueryClient();
  const { totpEnabled, isLoading } = useCapabilities();
  // What this page last turned it to: ahead of /api/me's refetch, and kept if that refetch fails.
  const [turned, setTurned] = useState<boolean | null>(null);
  const [enrollment, setEnrollment] = useState<TotpEnrollment | null>(null);
  const [newCodes, setNewCodes] = useState<readonly string[] | null>(null);
  const [confirmingOff, setConfirmingOff] = useState(false);
  const [busy, setBusy] = useState<Action | null>(null);
  const [failed, setFailed] = useState(false);
  // State alone lets a second click through before the re-render disables the button.
  const inFlight = useRef(false);

  // A failed action does not guess the state: it shows the error and reads /api/me again, since a
  // refusal may mean another tab changed it. Only an answered re-read replaces what this page last
  // turned it to; a failed one keeps everything, so an expired session's 401 never reads as "off".
  async function run(action: Action, step: () => Promise<void>) {
    if (inFlight.current) return;
    inFlight.current = true;
    setBusy(action);
    setFailed(false);
    try {
      await step();
    } catch {
      setFailed(true);
      queryClient.refetchQueries({ queryKey: ['me'] }, { throwOnError: true }).then(
        () => {
          setTurned(null);
        },
        () => undefined,
      );
    } finally {
      inFlight.current = false;
      setBusy(null);
    }
  }

  function turn(on: boolean) {
    setTurned(on);
    void queryClient.invalidateQueries({ queryKey: ['me'] });
  }

  const start = () =>
    run('enable', async () => {
      setEnrollment(await enableTotp());
    });

  const regenerate = () =>
    run('regenerate', async () => {
      setNewCodes(await regenerateBackupCodes());
    });

  const disable = () =>
    run('disable', async () => {
      try {
        await disableTotp();
      } finally {
        // Closed on failure too: the dialog would cover the error.
        setConfirmingOff(false);
      }
      setNewCodes(null);
      turn(false);
    });

  function verified() {
    setEnrollment(null);
    turn(true);
  }

  const status = turned ?? totpEnabled;

  return (
    <div className="flex flex-col gap-4 rounded-md border border-border bg-surface px-4 py-4">
      <div className="flex flex-wrap items-start justify-between gap-3">
        <div className="flex flex-col gap-1">
          <h3 className="text-[15.5px] font-semibold text-text">
            {t('settings.security.totp.title')}
          </h3>
          <p className="text-[13px] text-text-muted">{t('settings.security.totp.description')}</p>
        </div>
        {status === undefined ? null : (
          <Badge variant={status ? 'success' : 'secondary'}>
            {status ? t('settings.security.totp.statusOn') : t('settings.security.totp.statusOff')}
          </Badge>
        )}
      </div>

      {status === undefined && !isLoading ? (
        <p role="note" className="text-[13px] text-warning">
          {t('settings.security.totp.statusUnknown')}
        </p>
      ) : null}
      {turned === null ? null : (
        <p role="status" className="text-[13px] text-success">
          {turned
            ? t('settings.security.totp.enabledNotice')
            : t('settings.security.totp.disabledNotice')}
        </p>
      )}
      {status === false && enrollment === null ? (
        <Button className="w-fit" disabled={busy !== null} onClick={() => void start()}>
          {busy === 'enable'
            ? t('settings.security.totp.enabling')
            : t('settings.security.totp.enable')}
        </Button>
      ) : null}
      {enrollment === null ? null : (
        <TotpSetup
          enrollment={enrollment}
          onVerified={verified}
          onCancel={() => {
            setEnrollment(null);
          }}
        />
      )}
      {status === true ? (
        <div className="flex flex-wrap gap-2">
          <Button variant="outline" disabled={busy !== null} onClick={() => void regenerate()}>
            {busy === 'regenerate'
              ? t('settings.security.totp.regenerating')
              : t('settings.security.totp.regenerate')}
          </Button>
          <Button
            variant="outline"
            disabled={busy !== null}
            onClick={() => {
              setConfirmingOff(true);
            }}
          >
            {t('settings.security.totp.disable')}
          </Button>
        </div>
      ) : null}
      {newCodes === null ? null : (
        <div className="flex flex-col gap-3">
          <p role="status" className="text-[13px] text-success">
            {t('settings.security.totp.regeneratedNotice')}
          </p>
          <BackupCodes codes={newCodes} />
        </div>
      )}
      {failed ? (
        <Alert variant="destructive">
          <AlertDescription>{t('settings.security.totp.actionFailed')}</AlertDescription>
        </Alert>
      ) : null}
      <ConfirmDialog
        open={confirmingOff}
        onOpenChange={setConfirmingOff}
        title={t('settings.security.totp.disableTitle')}
        description={t('settings.security.totp.disableDescription')}
        cancelLabel={t('settings.security.totp.cancel')}
        confirmLabel={t('settings.security.totp.disable')}
        confirmPending={busy === 'disable'}
        onConfirm={disable}
      />
    </div>
  );
}
