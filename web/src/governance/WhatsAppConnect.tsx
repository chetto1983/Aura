import { useEffect, useState } from 'react';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { useTranslation } from 'react-i18next';
import { WHATSAPP_CONNECT_QR_PATH, whatsappConnectLogout, whatsappConnectStatus } from './mcpApi';
import { useLookAgainOn } from './connectors/useConnectors';
import {
  CardAlert,
  CardBlock,
  PressRow,
  SettingsCard,
  TextRow,
  ValueRow,
} from '@/settings/SettingsRows';

// "Il tuo account" for WhatsApp, whose account is a paired phone. It polls the link (4s); while a
// scan is awaited it shows the server-rendered QR, fetched again every 3s (a tick cache-busts the
// <img>). No QR dependency here; the bridge renders it.

const QR_TICK_MS = 3000;
const STATUS_POLL_MS = 4000;

const COPY = 'governance.mcp.connect.';

/** The phone number inside the bridge's address for it, '' when it holds none. */
function phoneNumber(jid: string): string {
  const digits = /^\d+/.exec(jid)?.[0];
  return digits === undefined ? '' : `+${digits}`;
}

export function WhatsAppConnect() {
  const { t } = useTranslation();
  const queryClient = useQueryClient();
  const [tick, setTick] = useState(0);

  const status = useQuery({
    queryKey: ['connect', 'whatsapp', 'status'],
    queryFn: whatsappConnectStatus,
    refetchInterval: STATUS_POLL_MS,
    retry: false,
  });

  const paired = status.data?.paired;
  const waitingQR = paired === false;
  useLookAgainOn(undefined, paired === undefined ? undefined : String(paired));

  // The tick advances only while a scan is awaited, and its timer is cleared with the wait.
  useEffect(() => {
    if (!waitingQR) return undefined;
    const id = window.setInterval(() => {
      setTick((n) => n + 1);
    }, QR_TICK_MS);
    return () => {
      window.clearInterval(id);
    };
  }, [waitingQR]);

  const logout = useMutation({
    mutationFn: whatsappConnectLogout,
    onSuccess: () => {
      void queryClient.invalidateQueries({ queryKey: ['connect', 'whatsapp', 'status'] });
    },
  });
  const press = () => {
    logout.mutate();
  };
  const number = phoneNumber(status.data?.jid ?? '');

  return (
    <SettingsCard title={t('governance.mcp.account.title')}>
      {status.isLoading ? (
        <TextRow>{t(`${COPY}checking`)}</TextRow>
      ) : status.isError ? (
        <TextRow>{t(`${COPY}offline`)}</TextRow>
      ) : paired === true ? (
        <>
          <TextRow>{t(`${COPY}connected`)}</TextRow>
          {number === '' ? null : <ValueRow label={t(`${COPY}number`)} value={number} />}
          <PressRow
            label={t(`${COPY}unlink`)}
            tone="danger"
            busy={logout.isPending}
            onPress={press}
          />
          {logout.isError ? <CardAlert>{t(`${COPY}unlinkError`)}</CardAlert> : null}
        </>
      ) : (
        <>
          <CardBlock>
            <p className="text-base text-text">{t(`${COPY}scanInstructions`)}</p>
            <img
              src={`${WHATSAPP_CONNECT_QR_PATH}?ts=${String(tick)}`}
              alt={t(`${COPY}qrAlt`)}
              width={264}
              height={264}
              className="h-auto max-w-full self-center rounded-md border border-border bg-surface p-2"
            />
            {/* A pairing code lives about a minute: a page opened a while after the bridge
                started shows a dead code that renders perfectly and scans into nothing.
                Logout re-arms pairing, so it doubles as "give me a live code". */}
            <p className="text-[0.9rem] text-text-muted">{t(`${COPY}qrExpiryNote`)}</p>
          </CardBlock>
          <PressRow label={t(`${COPY}newCode`)} busy={logout.isPending} onPress={press} />
          {logout.isError ? <CardAlert>{t(`${COPY}newCodeError`)}</CardAlert> : null}
        </>
      )}
    </SettingsCard>
  );
}
