import { useEffect, useRef, type ReactNode } from 'react';
import { useMutation, useQueryClient } from '@tanstack/react-query';
import { useTranslation } from 'react-i18next';
import { useRemoteAccess } from '../remoteAccess/useRemoteAccess';
import { SettingsCard, SwitchRow } from '../SettingsRows';
import { keepOfferRefused } from './offerMemory';
import { turnOffPush, turnOnPush, type PushSupport } from './pushDevice';
import { PUSH_SUPPORT_KEY, usePushSupport } from './usePushSupport';
import { Spinner } from '@/components/Spinner';
import { Button } from '@/components/ui/button';

// DeviceNotificationsSection turns this browser's notifications on and off. While they are off a
// box over the switch says so and offers to turn them on; where they cannot work the box alone says
// what to do. It draws nothing on a server that sends none.

/** What the box says in each state that has one. */
const SENTENCES = {
  ready: 'settings.notifications.off',
  address: 'settings.push.address',
  blocked: 'settings.push.blocked',
  'home-screen': 'settings.push.homeScreen',
  unsupported: 'settings.push.unsupported',
} as const;

async function turnTo(on: boolean): Promise<PushSupport> {
  if (on) return turnOnPush();
  await turnOffPush();
  return 'ready';
}

/** The browser's own name, for the settings that unblock its notifications. */
function browserName(): string {
  const names = [
    ['Edge', /Edg/],
    ['Samsung Internet', /SamsungBrowser/],
    ['Opera', /OPR/],
    ['Firefox', /Firefox|FxiOS/],
    ['Chrome', /Chrome|CriOS/],
  ] as const;
  return names.find(([, mark]) => mark.test(navigator.userAgent))?.[0] ?? 'Safari';
}

interface DeviceNotificationsSectionProps {
  /** Opens the remote access page; null for a person who has none. */
  readonly onOpenRemoteAccess: (() => void) | null;
}

export function DeviceNotificationsSection({
  onOpenRemoteAccess,
}: DeviceNotificationsSectionProps) {
  const { t } = useTranslation();
  const queryClient = useQueryClient();
  const turn = useMutation({
    mutationFn: turnTo,
    onSuccess: (next, on) => {
      // Turned off by hand: the chat does not offer it again.
      if (!on) keepOfferRefused();
      queryClient.setQueryData<PushSupport | null>(PUSH_SUPPORT_KEY, next);
    },
    // It may have been done halfway, so the state is read again.
    onError: () => queryClient.invalidateQueries({ queryKey: PUSH_SUPPORT_KEY }),
  });
  const status = usePushSupport({ refetchOnWindowFocus: !turn.isPending });
  const support = status.data;

  const switchRef = useRef<HTMLButtonElement>(null);
  // The box leaves with its button once the device is on: the focus goes to what it turned on.
  const pressedInBox = useRef(false);
  useEffect(() => {
    if (turn.isPending || !pressedInBox.current) return;
    pressedInBox.current = false;
    if (support === 'on') switchRef.current?.focus();
  }, [support, turn.isPending]);

  function turnDevice(on: boolean) {
    // What a read that is still running finds is older than the press.
    void queryClient.cancelQueries({ queryKey: PUSH_SUPPORT_KEY });
    turn.mutate(on);
  }

  if (status.isLoadingError) {
    return (
      <Frame>
        <p role="alert" className="px-3 text-[0.9rem] text-danger">
          {t('settings.push.unread')}
        </p>
      </Frame>
    );
  }
  if (support === undefined || support === null) return null;
  // An on that an off cancelled ends `ready` too, with the question already answered.
  const granted = 'Notification' in window && Notification.permission === 'granted';
  const unanswered = support === 'ready' && turn.isSuccess && turn.variables && !granted;

  return (
    <Frame>
      {support === 'on' ? null : (
        <div className="flex flex-wrap items-center gap-3 rounded-lg bg-accent px-4 py-3.5 text-accent-text">
          <p className="min-w-0 flex-[1_1_12rem] text-[1.0325rem] leading-snug">
            {t(SENTENCES[support], { browser: browserName() })}
          </p>
          {support === 'ready' ? (
            <BoxButton
              busy={turn.isPending}
              onPress={() => {
                pressedInBox.current = true;
                turnDevice(true);
              }}
            >
              {t('settings.push.offer.accept')}
            </BoxButton>
          ) : null}
          {support === 'address' && onOpenRemoteAccess !== null ? (
            <RemoteAccessLink onOpen={onOpenRemoteAccess} />
          ) : null}
          {unanswered ? (
            <p role="status" className="basis-full text-[0.9rem]">
              {t('settings.push.unanswered')}
            </p>
          ) : null}
        </div>
      )}
      {support === 'on' || support === 'ready' ? (
        <SettingsCard>
          <SwitchRow
            switchRef={switchRef}
            label={t('settings.push.heading')}
            hint={t('settings.push.pitch')}
            checked={support === 'on'}
            busy={turn.isPending}
            error={turn.isError ? t('settings.push.error') : undefined}
            onChange={turnDevice}
          />
        </SettingsCard>
      ) : null}
    </Frame>
  );
}

function Frame({ children }: { readonly children: ReactNode }) {
  const { t } = useTranslation();
  return (
    <section aria-label={t('settings.push.heading')} className="flex flex-col gap-4">
      {children}
    </section>
  );
}

function BoxButton({
  busy = false,
  onPress,
  children,
}: {
  readonly busy?: boolean;
  readonly onPress: () => void;
  readonly children: ReactNode;
}) {
  return (
    <Button
      type="button"
      disabled={busy}
      aria-busy={busy || undefined}
      onClick={onPress}
      className="rounded-full bg-accent-text px-5 text-bg hover:bg-accent-text hover:opacity-90"
    >
      {busy ? <Spinner /> : null}
      {children}
    </Button>
  );
}

/** Drawn only while remote access is off: once it is on, what is missing is its address, not the page. */
function RemoteAccessLink({ onOpen }: { readonly onOpen: () => void }) {
  const { t } = useTranslation();
  const { query } = useRemoteAccess();
  if (query.data?.enabled !== false) return null;
  return <BoxButton onPress={onOpen}>{t('settings.pages.remote-access')}</BoxButton>;
}
