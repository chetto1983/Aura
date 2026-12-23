import { useId } from 'react';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { BellRing } from 'lucide-react';
import { useTranslation } from 'react-i18next';
import { useRemoteAccess } from '../remoteAccess/useRemoteAccess';
import { fetchPushKey } from './pushApi';
import { readPushSupport, turnOffPush, turnOnPush, type PushSupport } from './pushDevice';
import { Spinner } from '@/components/Spinner';
import { Button } from '@/components/ui/button';
import { Switch } from '@/components/ui/switch';

// DeviceNotificationsSection turns this browser's notifications on and off. Where they cannot work
// the switch is replaced by the sentence that says what to do. It draws nothing on a server that
// sends none.

const PUSH_KEY = ['settings', 'push'] as const;

/** What each state says under the heading; on and ready have the switch beside it too. */
const SENTENCES = {
  on: 'settings.push.pitch',
  ready: 'settings.push.pitch',
  address: 'settings.push.address',
  blocked: 'settings.push.blocked',
  'home-screen': 'settings.push.homeScreen',
  unsupported: 'settings.push.unsupported',
} as const;

/** Null on a server that sends no notifications. */
async function readHere(): Promise<PushSupport | null> {
  return (await fetchPushKey()) === null ? null : readPushSupport();
}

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
  /** Opens the remote access pane; null for a person who has none. */
  readonly onOpenRemoteAccess: (() => void) | null;
}

export function DeviceNotificationsSection({
  onOpenRemoteAccess,
}: DeviceNotificationsSectionProps) {
  const { t } = useTranslation();
  const headingId = useId();
  const sentenceId = useId();
  const queryClient = useQueryClient();
  const turn = useMutation({
    mutationFn: turnTo,
    onSuccess: (next) => {
      queryClient.setQueryData<PushSupport | null>(PUSH_KEY, next);
    },
    // It may have been done halfway, so the state is read again.
    onError: () => queryClient.invalidateQueries({ queryKey: PUSH_KEY }),
  });
  // The person may come back from the browser's settings, or sign in after somebody else: the state
  // is read again each time, and the last one is kept only while this section is open.
  const status = useQuery({
    queryKey: PUSH_KEY,
    queryFn: readHere,
    retry: false,
    gcTime: 0,
    refetchOnWindowFocus: !turn.isPending,
  });

  if (status.isLoadingError) {
    return (
      <section aria-labelledby={headingId} className="flex max-w-3xl flex-col gap-3">
        <Heading id={headingId} />
        <p role="alert" className="text-[13px] text-danger">
          {t('settings.push.unread')}
        </p>
      </section>
    );
  }
  const support = status.data;
  if (support === undefined || support === null) return null;
  // An on that an off cancelled ends `ready` too, with the question already answered.
  const granted = 'Notification' in window && Notification.permission === 'granted';

  return (
    <section aria-labelledby={headingId} className="flex max-w-3xl flex-col items-start gap-3">
      <div className="flex min-h-11 w-full items-center justify-between gap-3">
        <Heading id={headingId} />
        {support === 'on' || support === 'ready' ? (
          <span className="flex shrink-0 items-center gap-2">
            {turn.isPending ? <Spinner /> : null}
            <Switch
              aria-labelledby={headingId}
              aria-describedby={sentenceId}
              checked={support === 'on'}
              disabled={turn.isPending}
              onCheckedChange={(next) => {
                // What a read that is still running finds is older than the press.
                void queryClient.cancelQueries({ queryKey: PUSH_KEY });
                turn.mutate(next);
              }}
              className="data-[state=checked]:bg-info"
            />
          </span>
        ) : null}
      </div>
      <p id={sentenceId} className="text-[15px] leading-relaxed text-text-muted">
        {t(SENTENCES[support], { browser: browserName() })}
      </p>
      {support === 'address' && onOpenRemoteAccess !== null ? (
        <RemoteAccessLink onOpen={onOpenRemoteAccess} />
      ) : null}
      {support === 'ready' && turn.isSuccess && turn.variables && !granted ? (
        <p role="status" className="text-[13px] text-text-muted">
          {t('settings.push.unanswered')}
        </p>
      ) : null}
      {turn.isError ? (
        <p role="alert" className="text-[13px] text-danger">
          {t('settings.push.error')}
        </p>
      ) : null}
    </section>
  );
}

function Heading({ id }: { readonly id: string }) {
  const { t } = useTranslation();
  return (
    <h2 id={id} className="flex items-center gap-2 text-[20px] font-semibold text-text">
      <BellRing aria-hidden="true" className="size-5 text-accent-text" />
      {t('settings.push.heading')}
    </h2>
  );
}

/** Drawn only while remote access is off: once it is on, what is missing is its address, not the pane. */
function RemoteAccessLink({ onOpen }: { readonly onOpen: () => void }) {
  const { t } = useTranslation();
  const { query } = useRemoteAccess();
  if (query.data?.enabled !== false) return null;
  return (
    <Button type="button" variant="outline" onClick={onOpen}>
      {t('remoteAccess.heading')}
    </Button>
  );
}
