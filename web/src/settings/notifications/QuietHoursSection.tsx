import { useEffect, useId, useState } from 'react';
import {
  useMutation,
  useQuery,
  useQueryClient,
  type UseMutationResult,
} from '@tanstack/react-query';
import { useTranslation } from 'react-i18next';
import { SettingsCard, SwitchRow } from '../SettingsRows';
import { fetchQuietHours, setQuietHours, type QuietHoursWindow } from './quietHoursApi';
import { keepWindow, lastWindow } from './quietHoursMemory';
import { Button } from '@/components/ui/button';
import { Input } from '@/components/ui/input';
import { Label } from '@/components/ui/label';

// QuietHoursSection is the person's «Non disturbare»: the hours when Aura keeps a notice aside and
// sends it when they end (internal/cron/quiet_hours.go). The switch is the state, so turning it on
// keeps a window at once, the last one seen on here or else the night; the two times change it with
// Save. It draws nothing where there is no database to keep it in, and says so when it cannot read
// it.

const QUIET_HOURS_KEY = ['settings', 'quiet-hours'] as const;
const NIGHT: Required<QuietHoursWindow> = { start: '22:00', end: '07:00' };

type SaveQuietHours = UseMutationResult<QuietHoursWindow, Error, QuietHoursWindow>;

export function QuietHoursSection() {
  const { t } = useTranslation();
  const queryClient = useQueryClient();
  const status = useQuery({ queryKey: QUIET_HOURS_KEY, queryFn: fetchQuietHours, retry: false });
  const save = useMutation({
    mutationFn: setQuietHours,
    // Offline it fails at once: a paused one would hold the switch, and save unasked later.
    networkMode: 'always',
    onSuccess: (next) => {
      queryClient.setQueryData<QuietHoursWindow | null>(QUIET_HOURS_KEY, next);
    },
  });

  const { start, end } = status.data ?? {};
  useEffect(() => {
    if (start !== undefined && end !== undefined) keepWindow(start, end);
  }, [start, end]);

  if (status.isError) {
    return (
      <SettingsCard title={t('settings.notifications.when')}>
        <p role="alert" className="px-4 py-3 text-[0.9rem] text-danger">
          {t('settings.quietHours.unread')}
        </p>
      </SettingsCard>
    );
  }
  const stored = status.data;
  if (stored === undefined || stored === null) return null;

  return (
    <SettingsCard title={t('settings.notifications.when')}>
      {/* Keyed by the stored window, so the times start again from what was saved. */}
      <QuietHoursRows
        key={`${stored.start ?? ''}-${stored.end ?? ''}`}
        stored={stored}
        save={save}
      />
    </SettingsCard>
  );
}

function QuietHoursRows({
  stored,
  save,
}: {
  readonly stored: QuietHoursWindow;
  readonly save: SaveQuietHours;
}) {
  const { t } = useTranslation();
  const fromId = useId();
  const toId = useId();
  const sameId = useId();
  const [first] = useState(() => ({ ...(lastWindow() ?? NIGHT), ...stored }));
  const [start, setStart] = useState(first.start);
  const [end, setEnd] = useState(first.end);
  const on = stored.start !== undefined;
  const same = start === end;
  const changed = start !== stored.start || end !== stored.end;

  return (
    <>
      <SwitchRow
        label={t('settings.quietHours.heading')}
        hint={t('settings.quietHours.pitch')}
        checked={save.isPending ? save.variables.start !== undefined : on}
        busy={save.isPending}
        error={save.isError ? t('settings.quietHours.error') : undefined}
        onChange={(next) => {
          save.mutate(next ? { start, end } : {});
        }}
      />
      {on ? (
        <form
          className="grid grid-cols-2 items-end gap-3 px-4 py-3"
          onSubmit={(event) => {
            event.preventDefault();
            save.mutate({ start, end });
          }}
        >
          <TimeField
            id={fromId}
            label={t('settings.quietHours.from')}
            value={start}
            same={same}
            sameId={sameId}
            onChange={setStart}
          />
          <TimeField
            id={toId}
            label={t('settings.quietHours.to')}
            value={end}
            same={same}
            sameId={sameId}
            onChange={setEnd}
          />
          {same ? (
            <p id={sameId} className="col-span-2 text-[0.9rem] text-danger">
              {t('settings.quietHours.same')}
            </p>
          ) : null}
          <Button
            type="submit"
            disabled={save.isPending || same || !changed}
            aria-busy={save.isPending || undefined}
            className="col-span-2 justify-self-end"
          >
            {t('settings.quietHours.save')}
          </Button>
        </form>
      ) : null}
    </>
  );
}

function TimeField({
  id,
  label,
  value,
  same,
  sameId,
  onChange,
}: {
  readonly id: string;
  readonly label: string;
  readonly value: string;
  readonly same: boolean;
  readonly sameId: string;
  readonly onChange: (next: string) => void;
}) {
  return (
    <div className="flex min-w-0 flex-col gap-1.5">
      <Label htmlFor={id} className="text-[0.9rem] font-medium">
        {label}
      </Label>
      <Input
        id={id}
        type="time"
        required
        value={value}
        className="min-h-[44px] w-full min-w-0 text-[1.0325rem] tabular-nums"
        aria-invalid={same || undefined}
        aria-describedby={same ? sameId : undefined}
        onChange={(event) => {
          onChange(event.target.value);
        }}
      />
    </div>
  );
}
