import { useId, useRef, useState } from 'react';
import { useQueryClient } from '@tanstack/react-query';
import { useTranslation } from 'react-i18next';
import { ShieldCheck } from 'lucide-react';
import { useCapabilities } from '../admin/useAdmin';
import { TotpSetup } from './TotpSetup';
import { enableTotp, type TotpEnrollment } from './securityApi';
import { Alert, AlertDescription } from '@/components/ui/alert';
import { Badge } from '@/components/ui/badge';
import { Button } from '@/components/ui/button';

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
    </section>
  );
}

// The phases are LibreChat's (off → QR, key and codes → first code → on). The key and the codes
// live only in this component's state, so leaving the section forgets them; TOTP stays off until
// Authula accepts the first code, and the next "turn on" starts over.
function TwoStepSignIn() {
  const { t } = useTranslation();
  const queryClient = useQueryClient();
  const { totpEnabled, isLoading } = useCapabilities();
  const [enrollment, setEnrollment] = useState<TotpEnrollment | null>(null);
  const [justEnabled, setJustEnabled] = useState(false);
  const [starting, setStarting] = useState(false);
  const [failed, setFailed] = useState(false);
  // State alone lets a second click through before the re-render disables the button.
  const startInFlight = useRef(false);

  async function start() {
    if (startInFlight.current) return;
    startInFlight.current = true;
    setStarting(true);
    setFailed(false);
    try {
      setEnrollment(await enableTotp());
    } catch {
      setFailed(true);
    } finally {
      startInFlight.current = false;
      setStarting(false);
    }
  }

  function verified() {
    setEnrollment(null);
    setJustEnabled(true);
    void queryClient.invalidateQueries({ queryKey: ['me'] });
  }

  const enabled = justEnabled || totpEnabled === true;
  const unknown = !enabled && totpEnabled === undefined;

  return (
    <div className="flex flex-col gap-4 rounded-md border border-border bg-surface px-4 py-4">
      <div className="flex flex-wrap items-start justify-between gap-3">
        <div className="flex flex-col gap-1">
          <h3 className="text-[15.5px] font-semibold text-text">
            {t('settings.security.totp.title')}
          </h3>
          <p className="text-[13px] text-text-muted">{t('settings.security.totp.description')}</p>
        </div>
        {unknown ? null : (
          <Badge variant={enabled ? 'success' : 'secondary'}>
            {enabled ? t('settings.security.totp.statusOn') : t('settings.security.totp.statusOff')}
          </Badge>
        )}
      </div>

      {unknown && !isLoading ? (
        <p role="note" className="text-[13px] text-warning">
          {t('settings.security.totp.statusUnknown')}
        </p>
      ) : null}
      {justEnabled ? (
        <p role="status" className="text-[13px] text-success">
          {t('settings.security.totp.enabledNotice')}
        </p>
      ) : null}
      {!enabled && totpEnabled === false && enrollment === null ? (
        <Button className="w-fit" disabled={starting} onClick={() => void start()}>
          {starting ? t('settings.security.totp.enabling') : t('settings.security.totp.enable')}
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
      {failed ? (
        <Alert variant="destructive">
          <AlertDescription>{t('settings.security.totp.actionFailed')}</AlertDescription>
        </Alert>
      ) : null}
    </div>
  );
}
