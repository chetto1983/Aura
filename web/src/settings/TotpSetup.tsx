import { useId, useState } from 'react';
import { useQueryClient } from '@tanstack/react-query';
import { useTranslation } from 'react-i18next';
import { QRCodeSVG } from 'qrcode.react';
import { ariaInvalid } from '../a11y/aria';
import { AuthRequestError } from '../auth/authConfig';
import { BackupCodes } from './BackupCodes';
import { CopyTextButton } from './CopyTextButton';
import { totpSecret, verifyTotp, type TotpEnrollment } from './securityApi';
import { Button } from '@/components/ui/button';
import { Input } from '@/components/ui/input';
import { Label } from '@/components/ui/label';

const CODE_LENGTH = 6;

type VerifyError = 'wrongCode' | 'actionFailed';

// Authula answers 401 to a wrong or stale code (its pending secret was replaced by a later
// enable), 422 to a malformed one and 400 to a refused request: the person retypes in each case.
function verifyErrorOf(err: unknown): VerifyError {
  return err instanceof AuthRequestError && [400, 401, 422].includes(err.status)
    ? 'wrongCode'
    : 'actionFailed';
}

function isUnauthorized(err: unknown): boolean {
  return err instanceof AuthRequestError && err.status === 401;
}

function groupedKey(secret: string): string {
  return (secret.match(/.{1,4}/g) ?? []).join(' ');
}

interface TotpSetupProps {
  readonly enrollment: TotpEnrollment;
  readonly onVerified: () => void;
  readonly onCancel: () => void;
}

/** The activation step: scan or type the key, keep the backup codes, confirm with a first code. */
export function TotpSetup({ enrollment, onVerified, onCancel }: TotpSetupProps) {
  const { t } = useTranslation();
  const queryClient = useQueryClient();
  const codeId = useId();
  const errorId = useId();
  const [code, setCode] = useState('');
  const [error, setError] = useState<VerifyError | null>(null);
  const [submitting, setSubmitting] = useState(false);
  const secret = totpSecret(enrollment.totpUri);

  async function submit() {
    if (submitting || code.length !== CODE_LENGTH) return;
    setSubmitting(true);
    setError(null);
    try {
      await verifyTotp(code);
      onVerified();
    } catch (err) {
      // Authula's 401 is also what a gone session gets, and it carries no session challenge.
      // /api/me's does: re-reading it lets the global redirect take an ended session to sign-in.
      if (isUnauthorized(err)) void queryClient.invalidateQueries({ queryKey: ['me'] });
      setError(verifyErrorOf(err));
      setCode('');
      setSubmitting(false);
    }
  }

  return (
    <div className="flex flex-col gap-6">
      <div className="flex flex-col gap-4 sm:flex-row sm:items-start">
        <div className="w-fit rounded-md bg-white p-3">
          <QRCodeSVG
            value={enrollment.totpUri}
            size={168}
            role="img"
            aria-label={t('settings.security.totp.qrLabel')}
          />
        </div>
        <div className="flex min-w-0 flex-col gap-2">
          <p className="text-[1.0325rem] text-text">{t('settings.security.totp.scan')}</p>
          <p className="text-[0.9rem] text-text-muted">{t('settings.security.totp.keyLabel')}</p>
          <div className="flex flex-wrap items-center gap-2">
            <code className="rounded-md border border-border bg-surface-2 px-3 py-2 font-mono text-[0.9rem] break-all text-text">
              {groupedKey(secret)}
            </code>
            <CopyTextButton text={secret} label={t('settings.security.totp.copyKey')} />
          </div>
        </div>
      </div>

      <BackupCodes codes={enrollment.backupCodes} />

      <form
        noValidate
        onSubmit={(event) => {
          event.preventDefault();
          void submit();
        }}
        className="flex flex-col gap-2"
      >
        <Label htmlFor={codeId}>{t('settings.security.totp.codeLabel')}</Label>
        <div className="flex flex-wrap items-center gap-2">
          <Input
            id={codeId}
            name="code"
            value={code}
            onChange={(event) => {
              setCode(event.target.value.replace(/\D/g, '').slice(0, CODE_LENGTH));
            }}
            inputMode="numeric"
            autoComplete="one-time-code"
            maxLength={CODE_LENGTH}
            className="w-40 font-mono tracking-[0.3em]"
            aria-invalid={ariaInvalid(error !== null)}
            aria-describedby={error === null ? undefined : errorId}
          />
          <Button type="submit" disabled={submitting || code.length !== CODE_LENGTH}>
            {submitting
              ? t('settings.security.totp.confirming')
              : t('settings.security.totp.confirm')}
          </Button>
          <Button type="button" variant="ghost" onClick={onCancel}>
            {t('settings.security.totp.cancel')}
          </Button>
        </div>
        {error === null ? null : (
          <p id={errorId} role="alert" className="text-[0.9rem] text-danger">
            {error === 'wrongCode'
              ? t('settings.security.totp.wrongCode')
              : t('settings.security.totp.actionFailed')}
          </p>
        )}
      </form>
    </div>
  );
}
