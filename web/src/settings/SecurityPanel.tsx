import { useRef, useState } from 'react';
import { useQueryClient } from '@tanstack/react-query';
import { useTranslation } from 'react-i18next';
import { useCapabilities } from '../admin/useAdmin';
import { PasswordChangeForm } from '../auth/PasswordChangeForm';
import { goToSignIn } from '../auth/passwordChangeApi';
import { BackupCodes } from './BackupCodes';
import { CardAlert, CardBlock, PressRow, SettingsCard, TextRow } from './SettingsRows';
import { TotpSetup } from './TotpSetup';
import { disableTotp, enableTotp, regenerateBackupCodes, type TotpEnrollment } from './securityApi';
import { ConfirmDialog } from '@/components/ui/confirm-dialog';

/** The «Sicurezza» Settings page: every identity's own sign-in security. */
export function SecurityPanel() {
  return (
    <>
      <TwoStepSignIn />
      <PasswordChange />
    </>
  );
}

// A change ends every session of the account, this one included, so its end is the sign-in page.
function PasswordChange() {
  const { t } = useTranslation();
  return (
    <SettingsCard title={t('settings.security.password.title')}>
      <CardBlock>
        <p className="text-[0.9rem] text-text-faint">
          {t('settings.security.password.description')}
        </p>
        <PasswordChangeForm onDone={goToSignIn} />
      </CardBlock>
    </SettingsCard>
  );
}

type Action = 'enable' | 'regenerate' | 'disable';

// The phases are LibreChat's (off → QR, key and codes → first code → on; on → new codes or off).
// The key and the codes live only in this component's state, so leaving the section forgets them;
// TOTP stays off until Authula accepts the first code, and the next "turn on" starts over.
function TwoStepSignIn() {
  const { t } = useTranslation();
  const queryClient = useQueryClient();
  const { totpEnabled } = useCapabilities();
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
  const state = status
    ? t('settings.security.totp.statusOn')
    : t('settings.security.totp.statusOff');

  return (
    <SettingsCard title={t('settings.security.totp.title')}>
      <TextRow value={status === undefined ? undefined : state}>
        {t('settings.security.totp.description')}
      </TextRow>

      {status === undefined ? (
        <CardBlock>
          <p role="note" className="text-[0.9rem] text-warning">
            {t('settings.security.totp.statusUnknown')}
          </p>
        </CardBlock>
      ) : null}
      {turned === null ? null : (
        <CardBlock>
          <p role="status" className="text-[0.9rem] text-success">
            {turned
              ? t('settings.security.totp.enabledNotice')
              : t('settings.security.totp.disabledNotice')}
          </p>
        </CardBlock>
      )}
      {status === false && enrollment === null ? (
        <PressRow
          label={
            busy === 'enable'
              ? t('settings.security.totp.enabling')
              : t('settings.security.totp.enable')
          }
          disabled={busy !== null}
          onPress={() => void start()}
        />
      ) : null}
      {enrollment === null ? null : (
        <CardBlock>
          <TotpSetup
            enrollment={enrollment}
            onVerified={verified}
            onCancel={() => {
              setEnrollment(null);
            }}
          />
        </CardBlock>
      )}
      {status === true ? (
        <PressRow
          label={
            busy === 'regenerate'
              ? t('settings.security.totp.regenerating')
              : t('settings.security.totp.regenerate')
          }
          disabled={busy !== null}
          onPress={() => void regenerate()}
        />
      ) : null}
      {status === true ? (
        <PressRow
          label={t('settings.security.totp.disable')}
          tone="danger"
          disabled={busy !== null}
          onPress={() => {
            setConfirmingOff(true);
          }}
        />
      ) : null}
      {newCodes === null ? null : (
        <CardBlock>
          <p role="status" className="text-[0.9rem] text-success">
            {t('settings.security.totp.regeneratedNotice')}
          </p>
          <BackupCodes codes={newCodes} />
        </CardBlock>
      )}
      {failed ? <CardAlert>{t('settings.security.totp.actionFailed')}</CardAlert> : null}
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
    </SettingsCard>
  );
}
