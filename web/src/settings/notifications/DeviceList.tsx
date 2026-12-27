import { useEffect, useRef, useState } from 'react';
import { keepPreviousData, useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { useTranslation } from 'react-i18next';
import { wallClock } from '../../update/updateTime';
import { ActionRow, CardAlert, SettingsCard } from '../SettingsRows';
import { keepOfferRefused } from './pushMemory';
import { fetchPushDevices, removePushDevice, type PushDevice } from './pushApi';
import { keptDeviceId, turnOffPush } from './pushDevice';
import { PUSH_SUPPORT_KEY, usePushSupport } from './usePushSupport';
import { Button } from '@/components/ui/button';
import { ConfirmDialog } from '@/components/ui/confirm-dialog';

// DeviceList is every device Aura tells of what waits for the person, whatever this one can do: a
// computer that gets no notifications still takes a lost phone off.

const DEVICES_KEY = ['settings', 'push-devices'] as const;

/** By then the push service has answered for the notice that welcomes a device just turned on. */
const WELCOMED_MS = 4000;

interface DeviceRowData extends PushDevice {
  /** It is the browser that reads the list. */
  readonly here: boolean;
}

/** This device first, and the moment the list says "today" of. */
async function readDevices() {
  const devices = await fetchPushDevices();
  const id = keptDeviceId();
  const rows: DeviceRowData[] = devices.map((device) => ({ ...device, here: device.id === id }));
  rows.sort((a, b) => Number(b.here) - Number(a.here));
  return { rows, readAt: Date.now() };
}

export function DeviceList() {
  const { t } = useTranslation();
  const queryClient = useQueryClient();
  const listRef = useRef<HTMLUListElement>(null);
  const support = usePushSupport({ refetchOnWindowFocus: false });
  // Read once this device has renewed itself, and again whenever it is turned on or off.
  const list = useQuery({
    queryKey: [...DEVICES_KEY, support.data ?? 'unread'],
    queryFn: readDevices,
    enabled: !support.isPending && support.data !== null,
    placeholderData: keepPreviousData,
    refetchOnWindowFocus: true,
    retry: false,
  });
  const isOn = support.data === 'on';
  useEffect(() => {
    if (!isOn) return undefined;
    const timer = setTimeout(() => {
      void queryClient.invalidateQueries({ queryKey: DEVICES_KEY });
    }, WELCOMED_MS);
    return () => {
      clearTimeout(timer);
    };
  }, [isOn, queryClient]);
  const remove = useMutation({
    mutationFn: (device: DeviceRowData) =>
      device.here ? turnOffPush() : removePushDevice(device.id),
    // Offline it fails at once: a paused one would act unasked later.
    networkMode: 'always',
    onSuccess: async (_, device) => {
      // Turned off by hand: the chat does not offer it again.
      if (device.here) keepOfferRefused();
      // Off the list whatever the next read does; one already on its way still holds the device.
      await queryClient.cancelQueries({ queryKey: DEVICES_KEY });
      queryClient.setQueriesData<Awaited<ReturnType<typeof readDevices>>>(
        { queryKey: DEVICES_KEY },
        (kept) => kept && { ...kept, rows: kept.rows.filter(({ id }) => id !== device.id) },
      );
      // The pressed button goes with its row.
      listRef.current?.focus();
    },
    onSettled: async (_, __, device) => {
      if (device.here) await queryClient.invalidateQueries({ queryKey: PUSH_SUPPORT_KEY });
      await queryClient.invalidateQueries({ queryKey: DEVICES_KEY });
    },
  });

  if (list.isLoadingError) return <CardAlert>{t('settings.push.devices.unread')}</CardAlert>;
  if (list.data === undefined || list.data.rows.length === 0) return null;
  const { rows, readAt } = list.data;
  return (
    <SettingsCard title={t('settings.push.devices.heading')}>
      {remove.isError ? <CardAlert>{t('settings.push.error')}</CardAlert> : null}
      <ul
        ref={listRef}
        tabIndex={-1}
        aria-label={t('settings.push.devices.heading')}
        className="divide-y divide-border outline-none"
      >
        {rows.map((device) => (
          <DeviceRow
            key={device.id}
            device={device}
            readAt={readAt}
            busy={remove.isPending}
            onRemove={() => {
              remove.mutate(device);
            }}
          />
        ))}
      </ul>
    </SettingsCard>
  );
}

interface DeviceRowProps {
  readonly device: DeviceRowData;
  readonly readAt: number;
  readonly busy: boolean;
  readonly onRemove: () => void;
}

function DeviceRow({ device, readAt, busy, onRemove }: DeviceRowProps) {
  const { t, i18n } = useTranslation();
  const [asking, setAsking] = useState(false);
  const name = device.name === '' ? t('settings.push.devices.unnamed') : device.name;
  const removeName = t('settings.push.devices.removeNamed', { name });

  const when = (at: string) => {
    const { day, time } = wallClock(Date.parse(at), readAt, i18n.language);
    return { when: `${day}, ${time}` };
  };
  const { reachedAt, failingSince } = device;
  let state = t('settings.push.devices.never');
  if (failingSince !== undefined) state = t('settings.push.devices.failing', when(failingSince));
  else if (reachedAt !== undefined) state = t('settings.push.devices.reached', when(reachedAt));

  const button = (
    <Button
      type="button"
      variant="outline"
      size="sm"
      disabled={busy}
      aria-label={removeName}
      onClick={device.here ? onRemove : undefined}
    >
      {t('settings.push.devices.remove')}
    </Button>
  );
  return (
    <li>
      <ActionRow
        label={name}
        hint={device.here ? `${t('settings.push.devices.here')} · ${state}` : state}
      >
        {device.here ? (
          button
        ) : (
          <ConfirmDialog
            open={asking}
            onOpenChange={setAsking}
            trigger={button}
            title={removeName}
            description={t('settings.push.devices.question')}
            cancelLabel={t('settings.push.devices.cancel')}
            confirmLabel={t('settings.push.devices.remove')}
            onConfirm={() => {
              setAsking(false);
              onRemove();
            }}
          />
        )}
      </ActionRow>
    </li>
  );
}
